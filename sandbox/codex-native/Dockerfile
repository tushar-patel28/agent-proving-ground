# Build the task image first: docker build -t apg-sandbox:dev sandbox/
ARG BASE_IMAGE=apg-sandbox:dev
FROM ${BASE_IMAGE}
USER root
ARG CODEX_VERSION=0.174.0
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates git ripgrep nodejs npm \
    && rm -rf /var/lib/apt/lists/*
RUN npm install -g "@openai/codex@${CODEX_VERSION}" \
    && codex --version \
    && rm -rf /root/.npm /root/.codex
RUN mkdir -p /home/apg/.codex /login && chown -R 1000:1000 /home/apg /login
ENV HOME=/home/apg CODEX_HOME=/home/apg/.codex
USER 1000:1000
WORKDIR /workspace
CMD ["sleep", "infinity"]
