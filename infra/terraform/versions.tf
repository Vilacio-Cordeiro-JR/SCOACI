terraform {
  required_version = ">= 1.6"
  required_providers {
    google      = { source = "hashicorp/google", version = "~> 6.0" }
    google-beta = { source = "hashicorp/google-beta", version = "~> 6.0" }
    random      = { source = "hashicorp/random", version = "~> 3.6" }
  }
  # Estado remoto num bucket do próprio projeto (criar o bucket uma vez e descomentar):
  # backend "gcs" { bucket = "<projeto>-tfstate"  prefix = "scoaci" }
}

provider "google" {
  project = var.projeto
  region  = var.regiao
}

provider "google-beta" {
  project = var.projeto
  region  = var.regiao
}
