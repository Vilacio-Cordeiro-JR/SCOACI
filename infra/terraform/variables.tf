variable "projeto" {
  description = "ID do projeto Google Cloud (na entrega: o projeto da Prefeitura)."
  type        = string
}

variable "regiao" {
  description = "Região dos recursos. São Paulo mantém os dados no Brasil (LGPD)."
  type        = string
  default     = "southamerica-east1"
}

variable "ambiente" {
  type    = string
  default = "producao"
  validation {
    condition     = contains(["desenvolvimento", "homologacao", "producao"], var.ambiente)
    error_message = "ambiente deve ser desenvolvimento, homologacao ou producao."
  }
}

variable "database_url" {
  description = "URL do Neon (endpoint direto, sem -pooler), ex.: postgres://usuario:senha@ep-xxx.sa-east-1.aws.neon.tech/scoaci?sslmode=require. Passe por TF_VAR_database_url."
  type        = string
  sensitive   = true
}

variable "agenda_recorrentes" {
  description = "Cron (America/Sao_Paulo) que gera as OS recorrentes. Cada disparo acorda o Neon: mais frequente = mais CU-hora."
  type        = string
  default     = "*/15 7-19 * * 1-6"
}

variable "conta_faturamento" {
  description = "ID da conta de faturamento (XXXXXX-XXXXXX-XXXXXX) para o alerta de orçamento. Vazio = sem alerta."
  type        = string
  default     = ""
}

variable "orcamento_mensal" {
  description = "Valor do alerta de orçamento, na moeda da conta de faturamento."
  type        = number
  default     = 10
}

variable "run_max_instancias" {
  description = "Teto de instâncias do Cloud Run. Também limita custo e conexões: max × DB_MAX_CONEXOES < max_connections do Neon (0,25 CU ≈ 100)."
  type        = number
  default     = 3
}

variable "db_max_conexoes" {
  description = "Pool de conexões por instância do Cloud Run."
  type        = number
  default     = 5
}

variable "imagem_inicial" {
  description = "Imagem usada só na criação; depois o Cloud Build publica as versões reais."
  type        = string
  default     = "us-docker.pkg.dev/cloudrun/container/hello"
}

variable "proxies_confiaveis" {
  description = "Saltos de proxy confiáveis no X-Forwarded-For (Firebase Hosting + front-end do Google). Confira nos logs após o 1º deploy."
  type        = number
  default     = 2
}

variable "recaptcha_site_key" {
  description = "Chave pública do reCAPTCHA (vazio = captcha próprio do sistema). O segredo vai no Secret Manager à parte."
  type        = string
  default     = ""
}

variable "ntfy_url" {
  type    = string
  default = "https://ntfy.sh"
}

variable "evolution_url" {
  description = "URL da Evolution API (WhatsApp). Vazio = integração desligada."
  type        = string
  default     = ""
}

variable "evolution_instancia" {
  type    = string
  default = "scoaci"
}
