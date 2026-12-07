FROM golang:1.26-alpine@sha256:ecb67f987aa1a57794c91d19ade7ae0209f2f0f5496aaef9e6ae85ddf92d02ab AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY action ./action
COPY connector/httpaction ./connector/httpaction
COPY billing/stripetest ./billing/stripetest
COPY internal/gateway ./internal/gateway
COPY internal/ticketpreview ./internal/ticketpreview
COPY sandbox ./sandbox
COPY postgres ./postgres
COPY cmd/olonghon-gateway ./cmd/olonghon-gateway
RUN CGO_ENABLED=0 go build -trimpath -o /gateway ./cmd/olonghon-gateway

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /gateway /gateway
USER 65532:65532
ENTRYPOINT ["/gateway"]
CMD ["--listen", "0.0.0.0:8788"]
