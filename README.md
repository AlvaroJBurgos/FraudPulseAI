# FraudPulseAI

A real-time fraud detection portfolio project that simulates payment authorization. A Go API scores synthetic transactions and a Spring Boot service records an `APPROVE` or `BLOCK` decision in memory. Restarting Spring Boot clears the decisions.

## Run locally

Use Go 1.26 or newer, a JDK 17 or newer, and Maven 3.6.3 or newer. From the project root, start Spring Boot in PowerShell.

```powershell
.\scripts\dev-env.ps1
mvn -f action-processor/pom.xml spring-boot:run
```

The setup script uses the JDK on your path. Pass `-JavaHome 'C:\path\to\jdk'` to select a different JDK for that terminal. It also picks up a portable Go installation extracted to `.tools/go`.

In a second terminal, start Go.

```powershell
.\scripts\dev-env.ps1
cd fraud-detection
go test ./...
go run .
```

From the project root in a third terminal, submit synthetic transactions and verify the outcomes.

```powershell
.\scripts\demo.ps1
```

The demo checks an approval, a simulated block, decision lookup, and retries. Go listens on `127.0.0.1:8080` and Spring Boot on `127.0.0.1:8081`.

## Local data flow

```mermaid
sequenceDiagram
    participant Client as Transaction simulator
    participant Go as Go fraud detection API
    participant Spring as Spring Boot action processor
    participant Store as In-memory decision store
    Client->>Go: POST /transactions
    Go->>Go: Validate input and score the transaction
    Go->>Spring: POST /decisions
    Spring->>Store: Record or retrieve by transaction ID
    Store-->>Spring: Recorded decision
    Spring-->>Go: 200 and recorded decision
    Go-->>Client: 200 with outcome, score, and reasons
```

The API accepts a transaction ID, an amount in USD cents, the billing and purchase country codes, and a flag for a new device. For example, a `POST /transactions` with this body produces `BLOCK` and a risk score of 100.

```json
{
  "transactionId": "demo-001",
  "amountCents": 150000,
  "billingCountry": "ES",
  "purchaseCountry": "US",
  "newDevice": true
}
```

| Signal | Points |
| --- | ---: |
| Amount of USD 1,000 or more | 40 |
| Billing and purchase countries differ | 35 |
| New device | 25 |

A score of 60 or higher produces `BLOCK`. The rules are a baseline for the synthetic demo. Spring Boot returns the original decision when the same transaction is submitted again. A different transaction with the same ID receives HTTP 409. If Spring Boot is unavailable, Go returns HTTP 503. The caller can retry with the same transaction ID.

## Synthetic data for model development

The dataset in `model/data/synthetic_transactions.jsonl` contains one labeled transaction per line. Labels are assigned by the simulated scenario. Legitimate purchases while traveling and fraudulent purchases from a familiar device can share signals, which lets us compare a model against the Go rules on cases where they can make mistakes.

| Split | Transactions | Fraud labels |
| --- | ---: | ---: |
| Train | 4,200 | 210 |
| Validation | 900 | 45 |
| Test | 900 | 45 |

Use the amount in cents, country mismatch, and new-device flag as model inputs. `isFraud` is the target, `split` identifies the data partition, and `scenario` describes the simulated case for evaluation. Reserve the test split until after choosing a model and threshold. All metrics on this dataset describe simulated behavior.

### Set up Python and regenerate the data

Use Python 3.14. From the project root in PowerShell, create the environment and install the model dependency.

```powershell
python -m venv .\model\.venv
.\model\.venv\Scripts\python.exe -m pip install -r .\model\requirements.txt
.\model\.venv\Scripts\python.exe .\model\generate_transactions.py
```

The generator uses seed `42` by default to reproduce the included file. Pass `--seed` and `--output` to create a new sample in a separate file.

### Compare the trained models with the Go rules

From the project root in PowerShell, run the comparison with the existing Python environment and Go toolchain.

```powershell
.\model\.venv\Scripts\python.exe .\model\train_decision_tree.py --include-forest --include-boosting
```

The command fits a depth-limited decision tree, a 200-tree random forest, and 100 rounds of histogram gradient boosting on the same training split. Each model gets its own cutoff chosen on validation to catch the most fraud within the Go rules' limit on legitimate purchases blocked. The command reports fraud recall and the false-positive rate for all four scorers on the same held-out test split.

The comparison calls the same Go scoring function used by the HTTP API. You can run it with both services stopped. The original command runs the decision tree and Go comparison. Add `--dataset` followed by a JSON Lines path to evaluate a different dataset made by the generator.

On validation, the Go rules set a limit of 61 legitimate blocks out of 855 purchases. The forest blocked 49 and caught 26 of 45 fraud cases. Boosting blocked 55 and caught 28. These are the results on the 900 held-out synthetic transactions from the default seed `42` dataset.

| Scorer | Fraud caught | Legitimate purchases blocked |
| --- | ---: | ---: |
| Go rules | 25/45 (55.6%) | 70/855 (8.2%) |
| Decision tree | 19/45 (42.2%) | 12/855 (1.4%) |
| Random forest | 22/45 (48.9%) | 45/855 (5.3%) |
| Gradient boosting | 25/45 (55.6%) | 61/855 (7.1%) |

### Send a sample to Go

With the Go and Spring Boot services running, submit the nested `transaction` object and inspect its simulated label alongside the rule decision.

```powershell
$sample = Get-Content .\model\data\synthetic_transactions.jsonl -TotalCount 1 | ConvertFrom-Json
$sample | Select-Object isFraud, scenario
$body = ConvertTo-Json -InputObject $sample.transaction -Compress
Invoke-RestMethod -Uri http://127.0.0.1:8080/transactions -Method Post -ContentType 'application/json' -Body $body
```

## Planned Google Cloud architecture

```mermaid
flowchart LR
    client["Payment simulator"] -->|"Submit transaction"| intake["Go intake API"]
    intake -->|"Record pending transaction and event"| store[("Durable transaction and decision store")]
    store -->|"Publish queued transaction event"| queue["Google Cloud Pub/Sub"]
    queue -->|"Deliver transaction event"| scorer["Go scoring worker"]
    scorer -->|"Submit proposed decision"| action["Spring Boot action processor"]
    action -->|"Commit decision"| store
    client -->|"Read outcome"| action
    action -->|"Decision event"| notifications["Cloud Run notification function"]
    action -->|"Reason codes for review"| review["LangChain analyst assistant"]
```

Terraform will provision Google Cloud Pub/Sub and Google Kubernetes Engine for the Go and Spring Boot services. A transaction stays pending until the action processor commits a decision. A retry or redelivery uses the original transaction ID. The worker acknowledges the Pub/Sub message after the decision is saved. The Pub/Sub emulator will support local integration tests. [Google Cloud Pub/Sub emulator](https://docs.cloud.google.com/pubsub/docs/emulator)

The scoring rules provide an initial benchmark for evaluating a trained classifier on labeled transactions. LangChain can turn reason codes into an explanation for analysts reviewing a decision. [LangChain overview](https://docs.langchain.com/oss/python/langchain/overview)

## Performance and fraud metrics

The first benchmark target is 1,000 transactions per minute, p99 decision latency below 200 ms, and an HTTP error rate below 0.1%. With both services running locally, `k6 run loadtest/k6.js` submits transactions at that rate for one minute and verifies outcomes. Each iteration submits one transaction. The PowerShell setup script picks up a portable k6 executable in `.tools/k6`. [Grafana k6 constant arrival rate](https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/)

For the cloud flow, measure from submission until a stored decision is visible, including time spent pending. Run the 1,000 requests per second stress test separately and measure the saturation point. Report fraud recall and false-positive rates against labeled cases. A dollar estimate for prevented losses requires measured outcomes and documented assumptions.

### Local benchmark result

One minute on Windows with Go 1.26.11, Java 25.0.2, and k6 2.4.0 produced 1,001 decisions on synthetic transactions. Every outcome matched its test case, with zero HTTP errors and zero dropped iterations. The p95 latency was 20.67 ms and the p99 was 58.9 ms. These timings cover the local HTTP path, including scoring and in-memory recording.
