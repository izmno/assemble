# syntax=docker/dockerfile:1

FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/accounts ./services/accounts/cmd/accounts

FROM gcr.io/distroless/base-debian12:nonroot
COPY --from=build /out/accounts /accounts
USER nonroot:nonroot
EXPOSE 8080
ENTRYPOINT ["/accounts"]
