# Standalone build for the ai microservice.
#   docker build -t saportal-ai .
#   docker run -p 8011:8011 --env-file .env saportal-ai
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /bin/service .

FROM alpine:3.20
RUN adduser -D -u 10001 app && apk add --no-cache ca-certificates tzdata
USER app
COPY --from=build /bin/service /service
EXPOSE 8011
ENTRYPOINT ["/service"]
