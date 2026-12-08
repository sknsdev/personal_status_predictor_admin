# ---- сборка ----
FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod ./
RUN go mod download || true
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /out/psp-admin ./cmd/admin

# ---- рантайм ----
FROM alpine:3.21
RUN adduser -D -u 10001 psp
COPY --from=build /out/psp-admin /usr/local/bin/psp-admin
USER psp
EXPOSE 8081
ENTRYPOINT ["psp-admin"]
