FROM golang:1.27-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./backend/
COPY backend/libs ./backend/libs
RUN cd backend && go mod download
COPY backend ./backend
RUN cd backend && CGO_ENABLED=0 go build -trimpath -o /out/noodle .

FROM alpine:3.22
RUN adduser -D -u 10001 noodle && mkdir -p /data && chown noodle:noodle /data
COPY --from=build /out/noodle /app/noodle
COPY frontend /app/frontend
ENV DS_ADDR=0.0.0.0:19080 \
    DS_DATA_DIR=/data \
    DS_FRONTEND_DIR=/app/frontend
EXPOSE 19080
VOLUME /data
USER noodle
WORKDIR /app
ENTRYPOINT ["/app/noodle"]
CMD ["-config", "/data/config.json"]
