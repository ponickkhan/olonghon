FROM golang:1.26.12-alpine@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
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
