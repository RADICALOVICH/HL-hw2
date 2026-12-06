FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /users-api .

FROM alpine:3.23
COPY --from=build /users-api /usr/local/bin/users-api
USER 65534:65534
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/users-api"]
