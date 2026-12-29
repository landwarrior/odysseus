# ビルド用。Go の版は go.mod に合わせる。
# 別の CPU 向け（arm64 など）も、遅いエミュレーションを使わずクロスコンパイルで作る。
FROM --platform=$BUILDPLATFORM golang:1.27.5-alpine AS build
ARG TARGETOS TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w" -o /out/odysseus ./cmd/odysseus

# 実行用。
FROM alpine:3.24
# 「今日」の判定にサーバの時刻を使うので、タイムゾーンの情報を入れる。
# /data は名前付きボリュームの初期の所有者になるため、ここで作っておく。
RUN apk add --no-cache tzdata \
    && adduser -D -H -u 10001 odysseus \
    && install -d -o odysseus -g odysseus -m 700 /data
COPY --from=build /out/odysseus /usr/local/bin/odysseus
ENV TZ=Asia/Tokyo \
    ODYSSEUS_HTTP_ADDR=0.0.0.0:8080 \
    ODYSSEUS_DATA_DIR=/data \
    ODYSSEUS_OPEN_BROWSER=0
USER odysseus
VOLUME /data
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s \
    CMD wget -q -O /dev/null http://127.0.0.1:8080/login || exit 1
ENTRYPOINT ["/usr/local/bin/odysseus"]
