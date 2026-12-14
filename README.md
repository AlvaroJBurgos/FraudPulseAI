# FraudPulseAI

A real-time fraud detection portfolio project that simulates payment authorization. A Go API sends synthetic transactions to a Python gradient boosting model or scores them with its built-in rules. Spring Boot saves the original transaction and its `APPROVE` or `BLOCK` decision in a local SQLite database.

## Run with Docker Compose

Start Rancher Desktop with its Moby engine. From the project root in PowerShell, build and start the Go API, Python scorer, and Spring Boot, then run the demo. [Rancher Desktop container engine](https://docs.rancherdesktop.io/ui/preferences/container-engine/general/)

```powershell
docker compose up --build --wait
.\scripts\demo.ps1 -ExpectBoosting
```

The build pulls Docker Official Images from Amazon ECR Public. The scorer image trains gradient boosting from the included synthetic dataset and saves the validation cutoff during the build. Go and Spring Boot are available on localhost ports 8080 and 8081. Spring Boot keeps the SQLite file in the Compose `decisions` volume, which survives a container recreation.

Run `docker compose down` when you finish. The named volume keeps the saved decisions for the next run. [Docker volume lifecycle](https://docs.docker.com/engine/storage/volumes/#a-volumes-lifecycle)

## Run on Rancher Desktop Kubernetes

With Kubernetes enabled and the Moby engine selected in Rancher Desktop, run these commands from the project root. The manifest uses the locally built images. [Rancher Desktop local images](https://docs.rancherdesktop.io/tutorials/working-with-images/)

```powershell
docker compose build
kubectl --context rancher-desktop apply -f k8s/local.yaml
kubectl --context rancher-desktop -n fraudpulse wait --for=condition=available deployment --all --timeout=180s
```

In two separate PowerShell terminals, forward the Go and Spring Boot services to localhost.

```powershell
kubectl --context rancher-desktop -n fraudpulse port-forward service/fraud-detection 18080:8080
```

```powershell
kubectl --context rancher-desktop -n fraudpulse port-forward service/action-processor 18081:8081
```

From the project root, run the same demo against those ports.

```powershell
.\scripts\demo.ps1 -ExpectBoosting -FraudUrl http://127.0.0.1:18080 -ActionUrl http://127.0.0.1:18081
```

The `fraudpulse` namespace contains all three services. Spring Boot uses a persistent volume claim for the SQLite file and runs one replica. The claim keeps the decision when Kubernetes replaces the Spring Boot Pod. After rebuilding the local images for a code change, run `kubectl --context rancher-desktop -n fraudpulse rollout restart deployment` to replace the running Pods. [K3s local storage](https://docs.k3s.io/add-ons/storage)

## Plan Google Cloud infrastructure

Use the [GKE and Artifact Registry Terraform guide](infra/gke/README.md) to preview the cloud resources and estimate their costs.

## Run locally

Use Go 1.26 or newer, a JDK 17 or newer, and Maven 3.6.3 or newer. From the project root, start Spring Boot in PowerShell.

```powershell
.\scripts\dev-env.ps1
mvn -f action-processor/pom.xml spring-boot:run
```

The setup script uses the JDK on your path. Pass `-JavaHome 'C:\path\to\jdk'` to select a different JDK for that terminal. It also picks up a portable Go installation extracted to `.tools/go`.

Spring Boot creates the SQLite database on startup. The setup script points it to `action-processor/fraudpulse.sqlite` so it uses the same file across restarts. Set `FRAUD_DB_PATH` before startup to use a different local file.

### Run the gradient boosting demo

Set up the Python environment once. In a second terminal at the project root, export the trained model and its validation cutoff, then start the Python scorer. [Python setup](#set-up-python-and-regenerate-the-data)

```powershell
.\model\.venv\Scripts\python.exe .\model\train_decision_tree.py --export-boosting
.\model\.venv\Scripts\python.exe .\model\serve_gradient_boosting.py
```

In a third terminal at the project root, start Go with the model scorer enabled.

```powershell
.\scripts\dev-env.ps1
$env:FRAUD_MODEL_URL = 'http://127.0.0.1:8082/score'
cd fraud-detection
go run .
```

In another terminal at the project root, submit synthetic transactions and check the recorded outcomes.

```powershell
.\scripts\demo.ps1 -ExpectBoosting
```

The demo verifies an approval, a simulated block, the model's reason code, decision lookup, and retries. The export can be reused the next time you start the scorer. Re-export and restart Python to use a newly trained model.

### Run the Pub/Sub demo

Start Spring Boot and the Python gradient boosting scorer using the commands above. Install the Google Cloud CLI, then run `gcloud components install beta pubsub-emulator` once. The development script also picks up a portable CLI extracted to `.tools/google-cloud-sdk`. [Google Cloud Pub/Sub emulator setup](https://docs.cloud.google.com/pubsub/docs/emulator)

In another PowerShell terminal at the project root, start the emulator.

```powershell
.\scripts\dev-env.ps1
$env:CLOUDSDK_CONFIG = Join-Path $PWD.Path '.tools\gcloud-config'
gcloud beta emulators pubsub start --project=fraudpulse-local --host-port=127.0.0.1:8085
```

In a new terminal at the project root, create the topic and subscription, then start the Go worker.

```powershell
.\scripts\dev-env.ps1
$env:PUBSUB_EMULATOR_HOST = '127.0.0.1:8085'
$env:FRAUD_MODEL_URL = 'http://127.0.0.1:8082/score'
New-Item -ItemType Directory -Force .tools | Out-Null
Set-Location .\fraud-detection
go run . pubsub-init
go run . pubsub-worker 2>&1 | Tee-Object -FilePath ..\.tools\pubsub-worker.log
```

From the project root in another terminal, run the duplicate-delivery check.

```powershell
.\scripts\dev-env.ps1
$env:PUBSUB_EMULATOR_HOST = '127.0.0.1:8085'
.\scripts\pubsub-demo.ps1
```

The script sends the same $1,500 purchase twice with one transaction ID. It waits for the worker to process both Pub/Sub messages and checks that Spring Boot keeps the original `BLOCK` decision and its saved cutoff. The worker acknowledges valid transactions after Spring Boot accepts the decision. Temporary scoring or recording failures can be retried by Pub/Sub.

### Verify the decision after a restart

Save the transaction ID printed by the Pub/Sub demo, then stop and restart Spring Boot using the commands above. Keep the emulator, worker, and scorer running. From the project root, fetch the saved decision before replaying the purchase with the same ID.

```powershell
$transactionId = Read-Host 'Blocked transaction ID'
Invoke-RestMethod -Uri "http://127.0.0.1:8081/decisions/$transactionId/review"
.\scripts\pubsub-demo.ps1 -TransactionId $transactionId
```

The database uses the transaction ID as its primary key. Identical retries return the first decision with its original transaction facts, model score, and cutoff. [SQLite conflict handling](https://www.sqlite.org/lang_upsert.html)

Use the transaction ID printed by the script to request a LangChain review after the decision is saved.

### Review a recorded purchase

Use LM Studio or Ollama to serve a chat model with structured output. The review uses its OpenAI-compatible API. [LM Studio setup](https://lmstudio.ai/docs/developer/openai-compat/structured-output) · [Ollama setup](https://docs.ollama.com/api/openai-compatibility)

From the project root, install the review dependencies, then enter the blocked transaction ID printed by either demo. Keep Spring Boot running so the command can read the saved purchase and decision.

```powershell
.\model\.venv\Scripts\python.exe -m pip install -r .\model\requirements-review.txt
$transactionId = Read-Host 'Blocked transaction ID'
.\model\.venv\Scripts\python.exe .\model\review_transaction.py $transactionId
```

The command defaults to LM Studio at `http://127.0.0.1:1234/v1`. For Ollama, pass `--model-url http://127.0.0.1:11434/v1`. The command uses the model automatically if the server lists one. Pass `--model` with a chat model ID when the server lists several. The corresponding environment variables are `FRAUD_REVIEW_MODEL_URL` and `FRAUD_REVIEW_MODEL`. For a server configured with authentication, set `FRAUD_REVIEW_API_KEY`.

Spring Boot records the model probability and cutoff with the transaction when gradient boosting supplies them. The review command summarizes those saved facts and uses LangChain to generate questions for the analyst to ask. Analysts run it on demand after the payment decision.

### Run the Go rule baseline

With Spring Boot running, start Go in a terminal where `FRAUD_MODEL_URL` is unset.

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

Go listens on `127.0.0.1:8080`, Spring Boot on `127.0.0.1:8081`, and the local Python scorer on `127.0.0.1:8082`.

## Local data flow

```mermaid
sequenceDiagram
    participant Client as Transaction simulator
    participant Go as Go fraud detection API
    participant Python as Python gradient boosting scorer
    participant Spring as Spring Boot action processor
    participant Store as In-memory decision store
    Client->>Go: POST /transactions
    Go->>Go: Validate input
    alt Gradient boosting enabled
        Go->>Python: POST /score
        Python-->>Go: Fraud score and block flag
    else Go rule baseline
        Go->>Go: Apply rules
    end
    Go->>Spring: POST /decisions
    Spring->>Store: Record or retrieve by transaction ID
    Store-->>Spring: Recorded decision
    Spring-->>Go: 200 and recorded decision
    Go-->>Client: 200 with outcome, score, and reasons
```

The API accepts a transaction ID, an amount in USD cents, the billing and purchase country codes, and a flag for a new device. Submit this body to `POST /transactions` to test a block.

```json
{
  "transactionId": "demo-001",
  "amountCents": 150000,
  "billingCountry": "ES",
  "purchaseCountry": "US",
  "newDevice": true
}
```

When gradient boosting is enabled, Python uses the saved cutoff to make the decision. Go displays the model's score as a whole percentage and tags the result `GRADIENT_BOOSTING`.

The Go rule baseline adds points for each matching signal and returns `BLOCK` at 60 points or higher.

| Signal | Points |
| --- | ---: |
| Amount of USD 1,000 or more | 40 |
| Billing and purchase countries differ | 35 |
| New device | 25 |

Spring Boot returns the original decision when the same transaction is submitted again. A different transaction with the same ID receives HTTP 409. If the configured model scorer or Spring Boot is unavailable, Go returns HTTP 503. The caller can retry with the same transaction ID.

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

The comparison calls the same Go scoring function as the HTTP API's rule baseline. You can run it with all services stopped. The command with no flags runs the decision tree and Go comparison. Add `--dataset` followed by a JSON Lines path to evaluate a different dataset made by the generator.

On validation, the Go rules set a limit of 61 legitimate blocks out of 855 purchases. The forest blocked 49 and caught 26 of 45 fraud cases. Boosting blocked 55 and caught 28. These are the results on the 900 held-out synthetic transactions from the default seed `42` dataset.

| Scorer | Fraud caught | Legitimate purchases blocked |
| --- | ---: | ---: |
| Go rules | 25/45 (55.6%) | 70/855 (8.2%) |
| Decision tree | 19/45 (42.2%) | 12/855 (1.4%) |
| Random forest | 22/45 (48.9%) | 45/855 (5.3%) |
| Gradient boosting | 25/45 (55.6%) | 61/855 (7.1%) |

### Send a sample to Go

With the local services running, submit the nested `transaction` object and inspect its simulated label alongside the recorded decision.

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
    action -->|"Recorded case for review"| review["LangChain analyst assistant"]
```

Terraform will provision Google Cloud Pub/Sub and Google Kubernetes Engine for the Go and Spring Boot services. A transaction stays pending until the action processor commits a decision. A retry or redelivery uses the original transaction ID. The local Go worker exercises this message flow with the Pub/Sub emulator. [Google Cloud Pub/Sub emulator](https://docs.cloud.google.com/pubsub/docs/emulator)

The scoring rules provide an initial benchmark for evaluating a trained classifier on labeled transactions. The LangChain review command summarizes recorded cases for analysts. [LangChain overview](https://docs.langchain.com/oss/python/langchain/overview)

## Performance and fraud metrics

The first benchmark target is 1,000 transactions per minute, p99 decision latency below 200 ms, and an HTTP error rate below 0.1%. With both services running locally, `k6 run loadtest/k6.js` submits transactions at that rate for one minute and verifies outcomes. Each iteration submits one transaction. The PowerShell setup script picks up a portable k6 executable in `.tools/k6`. [Grafana k6 constant arrival rate](https://grafana.com/docs/k6/latest/using-k6/scenarios/executors/constant-arrival-rate/)

For the cloud flow, measure from submission until a stored decision is visible, including time spent pending. Run the 1,000 requests per second stress test separately and measure the saturation point. Report fraud recall and false-positive rates against labeled cases. A dollar estimate for prevented losses requires measured outcomes and documented assumptions.

### Local benchmark result

One minute on Windows with the Go rule baseline, Java 25.0.2, and k6 2.4.0 produced 1,001 decisions on synthetic transactions. Every outcome matched its test case, with zero HTTP errors and zero dropped iterations. The p95 latency was 20.67 ms and the p99 was 58.9 ms. These timings cover the local HTTP path, including scoring and in-memory recording.
