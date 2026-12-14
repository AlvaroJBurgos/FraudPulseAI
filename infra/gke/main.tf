resource "google_project_service" "required" {
  for_each = toset([
    "artifactregistry.googleapis.com",
    "compute.googleapis.com",
    "container.googleapis.com",
    "iam.googleapis.com",
    "logging.googleapis.com",
    "monitoring.googleapis.com",
  ])

  service            = each.key
  disable_on_destroy = false
}

resource "google_compute_network" "fraudpulse" {
  name                    = "fraudpulse"
  auto_create_subnetworks = false

  depends_on = [google_project_service.required["compute.googleapis.com"]]
}

resource "google_compute_subnetwork" "gke" {
  name                     = "fraudpulse-gke"
  network                  = google_compute_network.fraudpulse.id
  region                   = var.region
  ip_cidr_range            = "10.40.0.0/24"
  private_ip_google_access = true

  secondary_ip_range {
    range_name    = "gke-pods"
    ip_cidr_range = "10.41.0.0/16"
  }

  secondary_ip_range {
    range_name    = "gke-services"
    ip_cidr_range = "10.42.0.0/24"
  }
}

resource "google_service_account" "gke_nodes" {
  account_id   = "fraudpulse-gke-nodes"
  display_name = "FraudPulseAI GKE nodes"

  depends_on = [google_project_service.required["iam.googleapis.com"]]
}

resource "google_project_iam_member" "gke_nodes" {
  project = var.project_id
  role    = "roles/container.defaultNodeServiceAccount"
  member  = "serviceAccount:${google_service_account.gke_nodes.email}"
}

resource "google_artifact_registry_repository" "images" {
  location      = var.region
  repository_id = "fraudpulse"
  description   = "Container images for FraudPulseAI"
  format        = "DOCKER"

  depends_on = [google_project_service.required["artifactregistry.googleapis.com"]]
}

resource "google_artifact_registry_repository_iam_member" "gke_nodes" {
  location   = google_artifact_registry_repository.images.location
  repository = google_artifact_registry_repository.images.repository_id
  role       = "roles/artifactregistry.reader"
  member     = "serviceAccount:${google_service_account.gke_nodes.email}"
}

resource "google_container_cluster" "fraudpulse" {
  name                = "fraudpulse"
  location            = var.region
  enable_autopilot    = true
  deletion_protection = false
  network             = google_compute_network.fraudpulse.id
  subnetwork          = google_compute_subnetwork.gke.id

  release_channel {
    channel = "REGULAR"
  }

  ip_allocation_policy {
    cluster_secondary_range_name  = "gke-pods"
    services_secondary_range_name = "gke-services"
  }

  private_cluster_config {
    enable_private_nodes = true
  }

  cluster_autoscaling {
    auto_provisioning_defaults {
      service_account = google_service_account.gke_nodes.email
    }
  }

  depends_on = [
    google_project_service.required["container.googleapis.com"],
    google_project_iam_member.gke_nodes,
  ]
}
