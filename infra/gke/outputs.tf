output "cluster_name" {
  description = "Name of the GKE cluster."
  value       = google_container_cluster.fraudpulse.name
}

output "region" {
  description = "Region shared by the GKE cluster and Artifact Registry."
  value       = var.region
}

output "docker_repository" {
  description = "Image repository path to prefix the Go, Spring Boot, and scorer image names."
  value       = "${var.region}-docker.pkg.dev/${var.project_id}/${google_artifact_registry_repository.images.repository_id}"
}
