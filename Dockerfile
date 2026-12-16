# 多阶段构建：整仓为上下文，SERVICE 构建参数选择服务，产物为自包含镜像
# 镜像内带 configs/，本地 compose 仍可用卷挂载覆盖
FROM golang:1.25 AS build
ARG SERVICE
ARG TARGETOS TARGETARCH
ARG GOPROXY=https://proxy.golang.org,direct
ENV GOPROXY=${GOPROXY}
WORKDIR /src
COPY . .
RUN cd services/${SERVICE} && GOWORK=off CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -mod=readonly -ldflags "-s -w" -o /out/server ./cmd

FROM alpine:3.21
RUN apk add --no-cache ca-certificates tzdata
ARG SERVICE
COPY --from=build /out/server /app/server
COPY services/${SERVICE}/configs /app/configs
WORKDIR /app
ENTRYPOINT ["/app/server"]
CMD ["configs/config.docker.yaml"]
