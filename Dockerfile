# Stage 1: compile the Go program.
FROM golang:1.27 AS build
WORKDIR /src
# Dependencies first: this layer is reused until go.mod or go.sum change.
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /fotodirbrowser ./cmd/fotodirbrowser

# Stage 2: a small image with only the program and the tools it calls.
FROM debian:trixie-slim
RUN apt-get update \
 && apt-get install -y --no-install-recommends ffmpeg libvips-tools \
 && rm -rf /var/lib/apt/lists/*
COPY --from=build /fotodirbrowser /usr/local/bin/fotodirbrowser
RUN useradd --system --uid 1000 app
USER app
EXPOSE 3000
ENTRYPOINT ["/usr/local/bin/fotodirbrowser"]