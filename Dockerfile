FROM golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY *.go ./
COPY public ./public
RUN CGO_ENABLED=0 go build -trimpath -ldflags='-s -w' -o /scoreable .

FROM alpine:3.22
WORKDIR /app
RUN mkdir -p /app/data && chmod 700 /app/data
COPY --from=build /scoreable /app/scoreable
ENV APP_PORT=8080
ENV APP_HOST=0.0.0.0
EXPOSE 8080
CMD ["/app/scoreable"]
