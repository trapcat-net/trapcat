# Trapcat in a container. See docs/docker.md.
FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG BUILD=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X github.com/trapcat-net/trapcat/internal/version.Build=$BUILD" -o /trapcat ./cmd/trapcat

FROM alpine:3.22
RUN adduser -D -H -u 10001 trapcat && mkdir /data && chown trapcat:trapcat /data && chmod 750 /data
COPY --from=build /trapcat /usr/local/bin/trapcat
COPY deploy/docker/start.sh /usr/local/bin/start-trapcat
RUN chmod 755 /usr/local/bin/start-trapcat
USER trapcat
ENV TRAPCAT_CONFIG=/data/config.yaml
VOLUME /data
EXPOSE 8787
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s CMD wget -qO- http://127.0.0.1:8787/v1/health || exit 1
CMD ["start-trapcat"]
