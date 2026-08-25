FROM golang:1.24-alpine AS build

WORKDIR /src
COPY go.mod *.go ./
RUN CGO_ENABLED=0 GOOS=linux go test ./... \
    && CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/cw701-video-merge .

FROM alpine:3.20

RUN apk add --no-cache ffmpeg

ENV TZ=UTC
WORKDIR /app
COPY --from=build /out/cw701-video-merge /usr/local/bin/cw701-video-merge
USER 65534:65534

ENTRYPOINT ["cw701-video-merge"]
CMD ["-source", "/input", "-output", "/output", "-state", "/state/state.json", "-mode", "day", "-settle", "30m", "-interval", "6h"]
