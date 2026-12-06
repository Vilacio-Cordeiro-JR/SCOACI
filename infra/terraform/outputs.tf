output "url_api" {
  description = "URL direta do Cloud Run (diagnóstico)."
  value       = google_cloud_run_v2_service.api.uri
}

output "url_site" {
  description = "Endereço do sistema (Firebase Hosting)."
  value       = "https://${var.projeto}.web.app"
}

output "repositorio_imagens" {
  value = local.imagem_repo
}
