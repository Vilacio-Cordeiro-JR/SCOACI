# syntax=docker/dockerfile:1
# Imagem do SCOACI para o Cloud Run: binário Go estático + front montado, sobre distroless (sem shell).

FROM golang:1.24-alpine AS build
RUN apk add --no-cache bash
WORKDIR /src
COPY . .
ARG VERSAO_BUILD=dev
# 1) front montado (web/dist é embutido; precisa existir antes de resolver os pacotes)
# 2) dependências nas versões fixas de scripts/dependencias.sh, com conferência de checksums (gera o go.sum)
RUN go run ./cmd/buildweb \
 && bash scripts/dependencias.sh \
 && go test ./... \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/scoaci ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
ARG VERSAO_BUILD=dev
ENV PORT=8080 WEB_DIR=/web/dist VERSAO_BUILD=${VERSAO_BUILD}
COPY --from=build /out/scoaci /scoaci
COPY --from=build /src/web/dist /web/dist
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/scoaci"]
