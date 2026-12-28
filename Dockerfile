# syntax=docker/dockerfile:1
# PK95 Ticket: docker build --build-arg VERSION=0.1.0 -t pk95-ticket .
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG TARGETOS TARGETARCH VERSION=dev
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/pk95ticket .

FROM alpine:3.22
RUN apk add --no-cache ca-certificates \
	&& addgroup -S -g 10001 pk95ticket && adduser -S -D -H -u 10001 -G pk95ticket pk95ticket \
	&& mkdir /data && chown pk95ticket:pk95ticket /data && chmod 0700 /data
COPY --from=build /out/pk95ticket /usr/local/bin/pk95ticket
ENV PK95TICKET_DATA_DIR=/data TZ=Europe/Berlin
USER pk95ticket
VOLUME /data
EXPOSE 8097
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD wget -q -T 4 -O /dev/null http://127.0.0.1:8097/api/health
ENTRYPOINT ["pk95ticket"]
