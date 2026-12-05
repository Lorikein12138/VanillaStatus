FROM node:24-bookworm-slim@sha256:f3690d9da7fcdea20facb2f14f08cbd0f6e442164d8b4bae44f11e850597b48f AS frontend-tools

WORKDIR /src
ENV NEXT_TELEMETRY_DISABLED=1
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates git zstd \
    && rm -rf /var/lib/apt/lists/*

FROM frontend-tools AS default-theme
COPY scripts/build-default-theme.sh ./scripts/
COPY frontend/default-theme.patch ./frontend/
RUN bash scripts/build-default-theme.sh

FROM frontend-tools AS glass-theme
RUN npm install --global bun@1.4.2
COPY scripts/build-glass-theme.sh ./scripts/
COPY frontend/glass.patch ./frontend/
RUN bash scripts/build-glass-theme.sh /src/Glass.zip

FROM golang:1.25-bookworm@sha256:3b4a11519ad929d1e1d261a12cff056f0c85b735253d7d861346b9c6f8b36437 AS server

WORKDIR /src
ENV CGO_ENABLED=1
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=default-theme /src/web/public/defaultTheme/ ./web/public/defaultTheme/
ARG VERSION=1.6.2-vanillastatus.1
ARG REVISION=unknown
RUN go build -trimpath -ldflags="-s -w -X github.com/komari-monitor/komari/utils.CurrentVersion=${VERSION} -X github.com/komari-monitor/komari/utils.VersionHash=${REVISION}" -o /out/komari .

FROM debian:bookworm-slim@sha256:e67eeead736ff7bbe258ef088bff683635c561b1fcfefad0806c1df4ab49ce0e AS runtime

ARG VERSION=1.6.2-vanillastatus.1
ARG REVISION=unknown
LABEL org.opencontainers.image.title="VanillaStatus" \
      org.opencontainers.image.source="https://github.com/Lorikein12138/VanillaStatus" \
      org.opencontainers.image.version="${VERSION}" \
      org.opencontainers.image.revision="${REVISION}"
RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates curl tzdata \
    && rm -rf /var/lib/apt/lists/*
WORKDIR /app
COPY --from=server /out/komari /app/komari
COPY LICENSE NOTICE /usr/share/doc/vanillastatus/
ENV GIN_MODE=release \
    KOMARI_LISTEN=0.0.0.0:25774 \
    GODEBUG=disablethp=1
EXPOSE 25774
CMD ["/app/komari", "server"]

FROM runtime
COPY --from=glass-theme /src/Glass.zip /usr/share/vanillastatus/Glass.zip
