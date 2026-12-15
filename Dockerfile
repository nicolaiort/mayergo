FROM docker.io/library/golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN CGO_ENABLED=0 go build -trimpath -o /mayergo ./cmd/mayergo
RUN mkdir -m 700 /data

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /mayergo /mayergo
COPY --from=build --chown=65532:65532 /data /data
USER 65532:65532
ENTRYPOINT ["/mayergo"]
CMD ["serve"]
