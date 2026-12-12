FROM golang:1.25-alpine AS build

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/alchemy ./cmd/alchemy

FROM alpine:3.21
RUN apk add --no-cache ca-certificates && adduser -D -u 10001 alchemy
USER alchemy
WORKDIR /home/alchemy
COPY --from=build /out/alchemy /usr/local/bin/alchemy

ENV ALCHEMY_ADDR=0.0.0.0:7431 \
    ALCHEMY_HTTP_ADDR=0.0.0.0:7432

EXPOSE 7431 7432
ENTRYPOINT ["alchemy"]
