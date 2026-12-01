FROM golang:1.27-alpine AS build
WORKDIR /src
COPY backend/go.mod backend/go.sum ./backend/
RUN cd backend && go mod download
COPY backend ./backend
RUN cd backend && CGO_ENABLED=0 go build -trimpath -o /out/noodle .

FROM alpine:3.22
# tesseract reads photographed or scanned old exams; without it such uploads
# simply carry no text.
# poppler-utils reads pdf text with its spaces intact, tesseract reads
# photographed pages, tzdata keeps the timestamps local.
RUN apk add --no-cache tzdata poppler-utils tesseract-ocr tesseract-ocr-data-deu tesseract-ocr-data-eng \
    && adduser -D -u 10001 noodle && mkdir -p /data && chown noodle:noodle /data
COPY --from=build /out/noodle /app/noodle
# A built frontend, if one lies in frontend/dist; otherwise this is API only.
COPY frontend /app/frontend
ENV DS_ADDR=0.0.0.0:19080 \
    DS_DATA_DIR=/data \
    DS_FRONTEND_DIR=/app/frontend/dist \
    TZ=Europe/Berlin
EXPOSE 19080
VOLUME /data
USER noodle
WORKDIR /app
ENTRYPOINT ["/app/noodle"]
CMD ["-config", "/data/config.json"]
