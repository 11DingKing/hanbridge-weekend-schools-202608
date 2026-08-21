FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -o /out/hanbridge ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/hanbridge /app/hanbridge
ENV HANBRIDGE_DATA_DIR=/tmp/hanbridge-data
EXPOSE 8080
ENTRYPOINT ["/app/hanbridge"]
