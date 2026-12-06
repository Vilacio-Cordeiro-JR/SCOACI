# Infraestrutura completa do SCOACI num projeto Google Cloud — dimensionada para o NÍVEL GRATUITO.
# Banco: Neon PostgreSQL (plano Free, região aws-sa-east-1/São Paulo), fora do Google Cloud.
# Um "terraform apply" recria tudo no projeto da Prefeitura na entrega.

locals {
  servico     = "scoaci-api"
  job_migrar  = "scoaci-migrar"
  imagem_repo = "${var.regiao}-docker.pkg.dev/${var.projeto}/scoaci"
}

# ---------------------------------------------------------------- APIs
resource "google_project_service" "apis" {
  for_each = toset([
    "run.googleapis.com",
    "secretmanager.googleapis.com",
    "artifactregistry.googleapis.com",
    "cloudbuild.googleapis.com",
    "cloudscheduler.googleapis.com",
    "cloudtasks.googleapis.com",
    "firebase.googleapis.com",
    "firebasehosting.googleapis.com",
    "iam.googleapis.com",
  ])
  service            = each.value
  disable_on_destroy = false
}

# ---------------------------------------------------------------- Imagens
resource "google_artifact_registry_repository" "scoaci" {
  location      = var.regiao
  repository_id = "scoaci"
  format        = "DOCKER"
  description   = "Imagens do SCOACI"
  cleanup_policies {
    id     = "manter-ultimas-10"
    action = "KEEP"
    most_recent_versions { keep_count = 5 } # 0,5 GB grátis no Artifact Registry
  }
  depends_on = [google_project_service.apis]
}

# ---------------------------------------------------------------- Identidade do serviço
resource "google_service_account" "api" {
  account_id   = "scoaci-api"
  display_name = "SCOACI - Cloud Run"
}

resource "google_project_iam_member" "api" {
  for_each = toset([
    "roles/logging.logWriter",
    "roles/cloudtasks.enqueuer",
  ])
  project = var.projeto
  role    = each.value
  member  = "serviceAccount:${google_service_account.api.email}"
}

# ---------------------------------------------------------------- Banco (Neon PostgreSQL, plano Free)
# A URL de conexão (com senha) fica só no Secret Manager. Informe via variável de ambiente
# TF_VAR_database_url para não gravá-la em arquivo. Use o endpoint DIRETO (sem "-pooler").
resource "google_secret_manager_secret" "db_url" {
  secret_id = "scoaci-database-url"
  replication {
    user_managed {
      replicas { location = var.regiao }
    }
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "db_url" {
  secret      = google_secret_manager_secret.db_url.id
  secret_data = var.database_url
}

resource "google_secret_manager_secret_iam_member" "api_db_url" {
  secret_id = google_secret_manager_secret.db_url.id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.api.email}"
}

# Segredos da aplicação: HMAC do captcha/portão, chamadas do agendador e webhook do WhatsApp.
resource "random_password" "app" {
  for_each = toset(["segredo-app", "cron", "webhook"])
  length   = 48
  special  = false
}

resource "google_secret_manager_secret" "app" {
  for_each  = random_password.app
  secret_id = "scoaci-${each.key}"
  replication {
    user_managed {
      replicas { location = var.regiao }
    }
  }
  depends_on = [google_project_service.apis]
}

resource "google_secret_manager_secret_version" "app" {
  for_each    = random_password.app
  secret      = google_secret_manager_secret.app[each.key].id
  secret_data = each.value.result
}

resource "google_secret_manager_secret_iam_member" "api_app" {
  for_each  = google_secret_manager_secret.app
  secret_id = each.value.id
  role      = "roles/secretmanager.secretAccessor"
  member    = "serviceAccount:${google_service_account.api.email}"
}

# ---------------------------------------------------------------- Ambiente comum (serviço + job)
locals {
  env_comum = {
    AMBIENTE                 = var.ambiente
    DB_MAX_CONEXOES          = tostring(var.db_max_conexoes)
    LOG_LEVEL                = "info"
    COOKIE_SEGURO            = "true"
    PROXIES_CONFIAVEIS       = tostring(var.proxies_confiaveis)
    CAPTCHA_PROVEDOR         = var.recaptcha_site_key == "" ? "local" : "recaptcha"
    RECAPTCHA_SITE_KEY       = var.recaptcha_site_key
    NTFY_URL                 = var.ntfy_url
    LINK_SITE                = "https://${var.projeto}.web.app/app"
    EVOLUTION_URL            = var.evolution_url
    EVOLUTION_INSTANCIA      = var.evolution_instancia
  }
  segredos = {
    SEGREDO_APP     = "segredo-app"
    CRON_SEGREDO    = "cron"
    WEBHOOK_SEGREDO = "webhook"
  }
}

# ---------------------------------------------------------------- API (Cloud Run)
resource "google_cloud_run_v2_service" "api" {
  name                = local.servico
  location            = var.regiao
  ingress             = "INGRESS_TRAFFIC_ALL"
  deletion_protection = false

  template {
    service_account                  = google_service_account.api.email
    max_instance_request_concurrency = 80
    timeout                          = "60s"

    scaling {
      min_instance_count = 0
      max_instance_count = var.run_max_instancias
    }

    containers {
      image = var.imagem_inicial

      resources {
        limits            = { cpu = "1", memory = "512Mi" }
        cpu_idle          = true # cobrança por requisição (sem CPU fora delas)
        startup_cpu_boost = true
      }

      dynamic "env" {
        for_each = local.env_comum
        content {
          name  = env.key
          value = env.value
        }
      }
      env {
        name = "DATABASE_URL"
        value_source {
          secret_key_ref {
            secret  = google_secret_manager_secret.db_url.secret_id
            version = "latest"
          }
        }
      }
      dynamic "env" {
        for_each = local.segredos
        content {
          name = env.key
          value_source {
            secret_key_ref {
              secret  = google_secret_manager_secret.app[env.value].secret_id
              version = "latest"
            }
          }
        }
      }

      startup_probe {
        http_get { path = "/healthz" }
        initial_delay_seconds = 0
        period_seconds        = 2
        failure_threshold     = 15
      }
      liveness_probe {
        http_get { path = "/healthz" }
        period_seconds = 30
      }
    }
  }

  # O Cloud Build publica as imagens; o Terraform não deve desfazer o deploy.
  lifecycle {
    ignore_changes = [template[0].containers[0].image, client, client_version]
  }

  depends_on = [google_project_iam_member.api, google_secret_manager_secret_iam_member.api_db_url, google_secret_manager_secret_iam_member.api_app]
}

# Acesso público: o Firebase Hosting (rewrite /api/**) chama o Cloud Run como cliente anônimo.
# A autenticação do SCOACI é feita na aplicação (sessão). Se a organização da Prefeitura bloquear
# "allUsers" (política de domínio restrito), use o Load Balancer + IAP como alternativa.
resource "google_cloud_run_v2_service_iam_member" "publico" {
  name     = google_cloud_run_v2_service.api.name
  location = var.regiao
  role     = "roles/run.invoker"
  member   = "allUsers"
}

# ---------------------------------------------------------------- Migração (Cloud Run Job)
resource "google_cloud_run_v2_job" "migrar" {
  name                = local.job_migrar
  location            = var.regiao
  deletion_protection = false

  template {
    task_count = 1
    template {
      service_account = google_service_account.api.email
      max_retries     = 0
      timeout         = "600s"

      containers {
        image = var.imagem_inicial
        args  = ["migrar", "up"]

        dynamic "env" {
          for_each = local.env_comum
          content {
            name  = env.key
            value = env.value
          }
        }
        env {
          name = "DATABASE_URL"
          value_source {
            secret_key_ref {
              secret  = google_secret_manager_secret.db_url.secret_id
              version = "latest"
            }
          }
        }
      }
    }
  }

  lifecycle {
    ignore_changes = [template[0].template[0].containers[0].image, client, client_version]
  }
}

# ---------------------------------------------------------------- Front (Firebase Hosting)
resource "google_firebase_project" "padrao" {
  provider   = google-beta
  project    = var.projeto
  depends_on = [google_project_service.apis]
}

# O site padrão do Hosting (https://<projeto>.web.app) é criado junto com o projeto Firebase.
# Domínio próprio (ex.: scoaci.bertioga.sp.gov.br): adicionar pelo console do Firebase Hosting (exige DNS da Prefeitura).

# ---------------------------------------------------------------- Cloud Build pode publicar
data "google_project" "atual" {}

resource "google_project_iam_member" "cloudbuild" {
  for_each = toset([
    "roles/run.admin",
    "roles/iam.serviceAccountUser",
    "roles/artifactregistry.writer",
    "roles/firebasehosting.admin",
  ])
  project = var.projeto
  role    = each.value
  member  = "serviceAccount:${data.google_project.atual.number}@cloudbuild.gserviceaccount.com"
}

# ---------------------------------------------------------------- Agendador (Cloud Scheduler)
# Autenticação: cabeçalho X-Cron-Segredo. 2 jobs (o Scheduler dá 3 grátis por conta de faturamento).
# Cada disparo acorda o Neon (que dorme após 5 min sem uso): a agenda das recorrentes fica no horário
# de expediente para caber nas 100 CU-hora/mês do plano Free. Recorrências fora dessa janela são
# recuperadas no 1º disparo seguinte (tolerância de 3 h em ordens.SlotsDevidos).
resource "google_cloud_scheduler_job" "cron" {
  for_each = {
    recorrentes = { agenda = var.agenda_recorrentes, caminho = "/interno/cron/recorrentes" }
    limpeza     = { agenda = "7 12 * * 1-5", caminho = "/interno/cron/limpeza" }
  }
  name      = "scoaci-${each.key}"
  region    = var.regiao
  schedule  = each.value.agenda
  time_zone = "America/Sao_Paulo"
  attempt_deadline = "120s"
  retry_config { retry_count = 2 }
  http_target {
    http_method = "POST"
    uri         = "${google_cloud_run_v2_service.api.uri}${each.value.caminho}"
    headers     = { "X-Cron-Segredo" = random_password.app["cron"].result }
  }
  depends_on = [google_project_service.apis]
}

# ---------------------------------------------------------------- Alerta de orçamento
# Avisa por e-mail (administradores da conta de faturamento) se aparecer qualquer custo.
resource "google_project_service" "orcamento" {
  count              = var.conta_faturamento == "" ? 0 : 1
  service            = "billingbudgets.googleapis.com"
  disable_on_destroy = false
}

resource "google_billing_budget" "scoaci" {
  count           = var.conta_faturamento == "" ? 0 : 1
  billing_account = var.conta_faturamento
  display_name    = "SCOACI - deve ficar em zero"
  budget_filter { projects = ["projects/${data.google_project.atual.number}"] }
  amount {
    specified_amount { units = tostring(var.orcamento_mensal) }
  }
  threshold_rules { threshold_percent = 0.01 }
  threshold_rules { threshold_percent = 0.5 }
  threshold_rules { threshold_percent = 1.0 }
  depends_on = [google_project_service.orcamento]
}
