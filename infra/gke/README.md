# Plan FraudPulseAI on Google Cloud

Terraform defines the cloud resources in a Google Cloud project you choose. The cluster and image repository both default to Madrid (`europe-southwest1`).

- **GKE Autopilot** runs Kubernetes and manages the worker nodes. FraudPulseAI can use it to run the existing Go, Spring Boot, and Python containers. [GKE Autopilot](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/autopilot-overview)
- **Artifact Registry** stores the Docker images that GKE will pull. The registry output is the common prefix for the three image names. [Artifact Registry and GKE](https://docs.cloud.google.com/artifact-registry/docs/integrate-gke)
- **Networking and IAM** give the cluster its own VPC and subnet. The worker nodes use private IPs and Private Google Access. Their service account has the GKE node role and read access to this image repository. [GKE network isolation](https://docs.cloud.google.com/kubernetes-engine/docs/concepts/network-isolation)

The Terraform configuration covers the cluster, image repository, and their supporting resources. Publishing images and deploying the three services are later steps.

## Preview the plan locally

Run from the repository root in PowerShell. Use `terraform` from your PATH or set `$terraform` to `'.\.tools\terraform\terraform.exe'` if you have the project-local Windows binary.

```powershell
$terraform = 'terraform'
& $terraform '-chdir=infra/gke' init -backend=false
& $terraform '-chdir=infra/gke' fmt -check -recursive
& $terraform '-chdir=infra/gke' validate
& $terraform '-chdir=infra/gke' test -verbose
```

`init` downloads the Google provider and uses the version selected in the lock file. `validate` checks the configuration against the provider schema. The test generates a plan using a mock provider and an example project ID. Expect **13 to add, 0 to change, 0 to destroy**. The additions are six API enablements, one VPC, one subnet, one node service account, two IAM grants, one Docker repository, and one GKE cluster. [Terraform provider mocking](https://developer.hashicorp.com/terraform/language/tests/mocking)

## Review a plan against Google Cloud

Once you have a billing-enabled project, run these commands from the repository root. Use its project ID and sign in with the account that has access to it. [Terraform authentication on Google Cloud](https://docs.cloud.google.com/docs/terraform/authentication)

```powershell
.\scripts\dev-env.ps1
$projectId = Read-Host 'Google Cloud project ID'
gcloud auth application-default login
& $terraform '-chdir=infra/gke' plan -input=false "-var=project_id=$projectId" '-out=review.tfplan'
& $terraform '-chdir=infra/gke' show -no-color 'review.tfplan'
```

The live plan uses the selected project and Terraform state to calculate the changes. `show` opens the saved plan for review. A plan previews changes and an apply provisions them. Keep the plan file local because it can contain sensitive configuration. [Terraform plan](https://developer.hashicorp.com/terraform/cli/commands/plan)

## Estimate costs before deployment

The following estimates use public USD list prices and a 730-hour month.

| Item | Estimated monthly cost |
| --- | --- |
| GKE cluster management | $73 before credits at $0.10 per hour. An available monthly GKE credit of up to $74.40 per billing account can cover it. |
| Empty Artifact Registry repository | $0 in storage charges. |
| Artifact Registry with 1 GiB of images stored for the full month | About $0.05 with the 0.5 GiB account allowance available, or about $0.10 if it is already used. |

The cluster management fee accrues while the cluster exists. An eight-hour cluster costs $0.80 before the eligible credit. GKE charges for general-purpose Pods based on their CPU, memory, and ephemeral storage requests while they run. [GKE pricing](https://cloud.google.com/kubernetes-engine/pricing), [Artifact Registry pricing](https://cloud.google.com/artifact-registry/pricing)

As a reference for the later demo, assume one replica each of Go, Spring Boot, and the Python scorer, requesting 1 vCPU, 2 GiB of RAM, and 3 GiB of ephemeral storage in total. The rates displayed by default in Google's public Autopilot table put that at about **$40 per month** of continuous Pod usage. Use the Madrid rates for the deployment estimate. Persistent disk, network transfer, logging, and taxes are outside this example. [Google Cloud Pricing Calculator](https://cloud.google.com/products/calculator)
