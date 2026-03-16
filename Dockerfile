FROM golang:1.23-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -ldflags="-s -w" -o /discord-hook ./cmd/discord-hook

FROM gcr.io/distroless/static-debian12
COPY --from=build /discord-hook /discord-hook
ENTRYPOINT ["/discord-hook"]
