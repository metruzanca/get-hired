# syntax=docker/dockerfile:1

FROM golang:1.27.4-bookworm AS build
WORKDIR /src
COPY go.mod go.sum ./
COPY pluginapi/go.mod pluginapi/go.sum ./pluginapi/
RUN go mod download
COPY . .
ENV CGO_ENABLED=0
RUN go build -trimpath -ldflags="-s -w" -o /out/get-hired .
RUN cd plugins/hn-whoishiring && go build -trimpath -ldflags="-s -w" -o /out/plugins/get-hired-plugin-hn-whoishiring .
RUN cd plugins/reddit && go build -trimpath -ldflags="-s -w" -o /out/plugins/get-hired-plugin-reddit .

FROM node:22-bookworm-slim AS resume
WORKDIR /resume
COPY tools/resume/package.json tools/resume/package-lock.json ./
ENV PUPPETEER_SKIP_DOWNLOAD=1
RUN npm ci --omit=dev

FROM node:22-bookworm-slim AS runtime
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        ca-certificates \
        chromium \
        fonts-liberation \
        fonts-noto-color-emoji \
    && rm -rf /var/lib/apt/lists/*

WORKDIR /app
COPY --from=build /out/get-hired /app/get-hired
COPY --from=build /out/plugins /app/plugins
COPY docker-entrypoint.sh /app/docker-entrypoint.sh
RUN chmod +x /app/docker-entrypoint.sh
COPY tools/resume/package.json tools/resume/package-lock.json /app/tools/resume/
COPY --from=resume /resume/node_modules /app/tools/resume/node_modules

ENV HOME=/tmp \
    GH_DB=/data/get-hired.db \
    GH_PLUGINS_DIR=/app/plugins \
    GH_CHROME_PATH=/usr/bin/chromium \
    GH_APPLY_HEADLESS=1 \
    GH_BROWSER_DATA_DIR=/data/browser \
    GH_RESUME_CLI=/app/tools/resume/node_modules/.bin/resume \
    GH_RESUME_FILE=/data/resume.pdf \
    RESUME_PUPPETEER_NO_SANDBOX=1

EXPOSE 8080
ENTRYPOINT ["/app/docker-entrypoint.sh"]
CMD ["/app/get-hired"]
