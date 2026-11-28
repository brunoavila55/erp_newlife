FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
RUN go vet ./... && go test ./...
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/healthcheck ./cmd/healthcheck

# Alpine em vez de scratch: o OCR das etiquetas usa o Tesseract local, sem
# enviar fotos para serviços externos.
FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata tesseract-ocr tesseract-ocr-data-eng \
 && mkdir -p /data && chown 65534:65534 /data
COPY --from=build /out/api /usr/local/bin/api
COPY --from=build /out/healthcheck /usr/local/bin/healthcheck
USER 65534:65534
ENV DATA_DIR=/data TMPDIR=/tmp
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=3s --start-period=10s --retries=3 CMD ["healthcheck"]
ENTRYPOINT ["api"]
