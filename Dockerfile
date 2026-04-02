# 多阶段构建
FROM golang:1.25-alpine AS builder

# 安装必要的工具
RUN apk add --no-cache git make

# 设置工作目录
WORKDIR /app

# 复制 go mod 文件
COPY go.mod go.sum ./

# 下载依赖
RUN go mod download

# 复制源代码
COPY . .

# 构建应用
RUN CGO_ENABLED=0 go build -o server ./cmd/server

# 最终镜像
FROM alpine:latest

# 安装 OSTree
RUN apk add --no-cache ostree ca-certificates && update-ca-certificates

# 设置工作目录
WORKDIR /app

# 从构建阶段复制可执行文件
COPY --from=builder /app/server .
COPY --from=builder /app/static ./static

# 创建必要的目录
RUN mkdir -p /var/lib/linglong-hub/global /var/lib/linglong-hub/repos /tmp/uploads

# 暴露端口
EXPOSE 8080

# 运行应用
CMD ["./server"]
