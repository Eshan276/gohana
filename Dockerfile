# syntax=docker/dockerfile:1.7

# ---------- build stage ----------
FROM golang:1.25-alpine AS build

WORKDIR /src

# Cache module download separately from source so iterating on code doesn't
# re-fetch dependencies.
COPY go.mod go.sum ./
RUN go mod download

COPY . .

# Static binary, stripped, with reproducible build flags.
ARG VERSION=dev
ARG COMMIT=unknown
RUN CGO_ENABLED=0 GOOS=linux go build \
      -trimpath \
      -ldflags="-s -w -X main.Version=${VERSION} -X main.Commit=${COMMIT}" \
      -o /out/gohana \
      ./cmd/gohana

# ---------- runtime stage ----------
# Distroless static gives us /etc/ssl/certs and a non-root user with nothing
# else attached. ~2 MB.
FROM gcr.io/distroless/static-debian12:nonroot

WORKDIR /
COPY --from=build /out/gohana /gohana
COPY --from=build /src/LICENSE /LICENSE
COPY --from=build /src/NOTICE /NOTICE

# 7878 is gohana's default TCP wire port.
EXPOSE 7878

USER nonroot:nonroot

# Default to the TCP server. Override with:
#   docker run gohana -mode=repl
#   docker run gohana -mode=bench -sf=0.1
ENTRYPOINT ["/gohana"]
CMD ["-mode=serve", "-addr=:7878"]
