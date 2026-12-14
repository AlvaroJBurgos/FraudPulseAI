mock_provider "google" {}

variables {
  project_id = "fraudpulse-plan-example"
}

run "cloud_foundation" {
  command = plan

  assert {
    condition = (
      google_container_cluster.fraudpulse.enable_autopilot &&
      google_container_cluster.fraudpulse.private_cluster_config[0].enable_private_nodes &&
      google_compute_subnetwork.gke.private_ip_google_access
    )
    error_message = "The cluster must use Autopilot with private nodes that can reach Google APIs."
  }

  assert {
    condition = (
      google_container_cluster.fraudpulse.location == google_artifact_registry_repository.images.location &&
      google_artifact_registry_repository.images.format == "DOCKER"
    )
    error_message = "Artifact Registry must host Docker images in the cluster's region."
  }

  assert {
    condition = (
      google_artifact_registry_repository_iam_member.gke_nodes.repository == google_artifact_registry_repository.images.repository_id &&
      google_artifact_registry_repository_iam_member.gke_nodes.role == "roles/artifactregistry.reader"
    )
    error_message = "GKE nodes need image pull access scoped to the FraudPulseAI repository."
  }
}
