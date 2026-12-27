FROM node:24-bookworm-slim AS web
WORKDIR /web
COPY activity/package*.json ./
RUN npm ci
COPY activity/web ./web
RUN npm run build

FROM golang:1.26-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY internal ./internal
COPY cmd/activity ./cmd/activity
RUN CGO_ENABLED=0 go build -trimpath -o /activity-server ./cmd/activity

FROM scratch
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt
COPY --from=build /activity-server /activity-server
COPY --from=web /web/dist /activity/dist
USER 65534:65534
ENV REFRAIN_ACTIVITY_DIR=/music
EXPOSE 3333
ENTRYPOINT ["/activity-server"]
