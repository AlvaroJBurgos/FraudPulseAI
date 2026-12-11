package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"os/signal"
	"time"

	"cloud.google.com/go/pubsub/v2"
	"cloud.google.com/go/pubsub/v2/apiv1/pubsubpb"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/durationpb"
)

func runPubSub(command string, httpClient *http.Client, decisionsURL string, score transactionScorer) error {
	if os.Getenv("PUBSUB_EMULATOR_HOST") == "" {
		return errors.New("set PUBSUB_EMULATOR_HOST to the local emulator address")
	}
	project := os.Getenv("PUBSUB_PROJECT_ID")
	if project == "" {
		project = "fraudpulse-local"
	}
	topic := "projects/" + project + "/topics/transaction-topic"
	subscription := "projects/" + project + "/subscriptions/transaction-sub"

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if command != "pubsub-worker" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
	}
	client, err := pubsub.NewClient(ctx, project)
	if err != nil {
		return fmt.Errorf("connect to Pub/Sub: %w", err)
	}
	defer client.Close()

	switch command {
	case "pubsub-init":
		return initializePubSub(ctx, client, topic, subscription)
	case "pubsub-publish":
		publisher := client.Publisher(topic)
		publisher.PublishSettings.Timeout = 10 * time.Second
		defer publisher.Stop()
		return publishTransaction(ctx, publisher, os.Stdin, os.Stdout)
	case "pubsub-worker":
		log.Printf("listening for Pub/Sub transactions on %s", subscription)
		return receiveTransactions(ctx, client.Subscriber(subscription), httpClient, decisionsURL, score)
	default:
		return fmt.Errorf("unknown Pub/Sub command %q", command)
	}
}

func initializePubSub(ctx context.Context, client *pubsub.Client, topic, subscription string) error {
	_, err := client.TopicAdminClient.CreateTopic(ctx, &pubsubpb.Topic{Name: topic})
	if err != nil && status.Code(err) != codes.AlreadyExists {
		return fmt.Errorf("create transaction topic: %w", err)
	}
	_, err = client.SubscriptionAdminClient.CreateSubscription(ctx, &pubsubpb.Subscription{
		Name:  subscription,
		Topic: topic,
		RetryPolicy: &pubsubpb.RetryPolicy{
			MinimumBackoff: durationpb.New(time.Second),
			MaximumBackoff: durationpb.New(10 * time.Second),
		},
	})
	if status.Code(err) == codes.AlreadyExists {
		existing, err := client.SubscriptionAdminClient.GetSubscription(ctx, &pubsubpb.GetSubscriptionRequest{
			Subscription: subscription,
		})
		if err != nil {
			return fmt.Errorf("read transaction subscription: %w", err)
		}
		if existing.GetTopic() != topic {
			return fmt.Errorf("transaction subscription reads from %s, expected %s", existing.GetTopic(), topic)
		}
		return nil
	}
	if err != nil {
		return fmt.Errorf("create transaction subscription: %w", err)
	}
	return nil
}

func decodeQueuedTransaction(data []byte) (transaction, error) {
	if len(data) > maxTransactionBytes {
		return transaction{}, errors.New("transaction exceeds the request size limit")
	}
	return decodeTransaction(bytes.NewReader(data))
}

func publishTransaction(ctx context.Context, publisher *pubsub.Publisher, input io.Reader, output io.Writer) error {
	data, err := io.ReadAll(io.LimitReader(input, maxTransactionBytes+1))
	if err != nil {
		return fmt.Errorf("read transaction: %w", err)
	}
	if _, err := decodeQueuedTransaction(data); err != nil {
		return err
	}
	messageID, err := publisher.Publish(ctx, &pubsub.Message{Data: data}).Get(ctx)
	if err != nil {
		return fmt.Errorf("publish transaction: %w", err)
	}
	_, err = fmt.Fprintln(output, messageID)
	return err
}

func receiveTransactions(ctx context.Context, subscriber *pubsub.Subscriber, client *http.Client, decisionsURL string, score transactionScorer) error {
	return subscriber.Receive(ctx, func(ctx context.Context, message *pubsub.Message) {
		tx, err := decodeQueuedTransaction(message.Data)
		if err != nil {
			log.Printf("discarding Pub/Sub message %s: %v", message.ID, err)
			message.Ack()
			return
		}

		proposed, err := score(ctx, tx)
		if err != nil {
			log.Printf("retrying Pub/Sub message %s for %s after scoring error: %v", message.ID, tx.ID, err)
			message.Nack()
			return
		}
		recorded, err := recordDecision(ctx, client, decisionsURL, tx, proposed)
		switch {
		case errors.Is(err, errTransactionConflict):
			log.Printf("discarding Pub/Sub message %s for %s: %v", message.ID, tx.ID, err)
			message.Ack()
		case err != nil:
			log.Printf("retrying Pub/Sub message %s for %s after recording error: %v", message.ID, tx.ID, err)
			message.Nack()
		default:
			message.Ack()
			log.Printf("processed Pub/Sub message %s for %s: %s (%d/100)", message.ID, tx.ID, recorded.Outcome, recorded.RiskScore)
		}
	})
}
