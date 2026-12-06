# syntax=docker/dockerfile:1
# Imagem do SCOACI para o Cloud Run: binário Go estático + front montado, sobre distroless (sem shell).

FROM golang:1.24-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSAO_BUILD=dev
# o front é montado antes dos testes (a página protegida é embutida no binário)
RUN go run ./cmd/buildweb \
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
