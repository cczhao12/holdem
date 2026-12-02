# syntax=docker/dockerfile:1
#
# 基础镜像可以通过 build-arg 换成国内镜像源，例如：
#   docker compose build \
#     --build-arg GO_IMAGE=docker.m.daocloud.io/library/golang:1.25-alpine \
#     --build-arg RUNTIME_IMAGE=docker.m.daocloud.io/library/alpine:3.21
#
ARG GO_IMAGE=golang:1.25-alpine
ARG RUNTIME_IMAGE=alpine:3.21

FROM ${GO_IMAGE} AS build
WORKDIR /src
COPY go.mod ./
COPY . .
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 \
    go build -trimpath -ldflags "-s -w" -o /out/holdem ./cmd/server

FROM ${RUNTIME_IMAGE}
RUN adduser -D -H -u 10001 app
COPY --from=build /out/holdem /usr/local/bin/holdem
USER app
ENV POKER_PORT=28083 \
    TZ=Asia/Shanghai
EXPOSE 28083
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
    CMD wget -qO- http://127.0.0.1:28083/api/health || exit 1
ENTRYPOINT ["/usr/local/bin/holdem"]
