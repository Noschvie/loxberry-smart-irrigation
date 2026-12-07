FROM node:26-alpine

LABEL maintainer="Noschvie"
LABEL description="Smart Irrigation System"
LABEL version="2.2.1"

# RUN apk add --no-cache sqlite curl tzdata
RUN apk add --no-cache curl tzdata

WORKDIR /app

# Copy both files to use the lock file.
COPY package*.json ./

# better-sqlite3 13.x ships a suitable Alpine/musl prebuild.
# npm 11 nevertheless tries to run its implicit node-gyp install script.
RUN npm install --omit=dev --ignore-scripts

COPY src/ ./src/
COPY webfrontend/ ./webfrontend/

RUN mkdir -p /app/data /app/config /app/backups /app/logs

EXPOSE 3000

HEALTHCHECK --interval=30s --timeout=10s --start-period=5s --retries=3 \
    CMD curl -f http://localhost:3000/api/health || exit 1

ENV NODE_ENV=production \
    PORT=3000 \
    TZ=Europe/Vienna

CMD ["node", "src/server.js"]
