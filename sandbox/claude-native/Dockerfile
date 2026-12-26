# Build the existing task image first: docker build -t apg-sandbox:dev sandbox/
ARG BASE_IMAGE=apg-sandbox:dev
FROM ${BASE_IMAGE}
USER root
ARG CLAUDE_VERSION=2.1.347
RUN apt-get update && apt-get install -y --no-install-recommends \
    ca-certificates curl git ripgrep \
    && rm -rf /var/lib/apt/lists/*
RUN curl -fsSL https://claude.ai/install.sh -o /tmp/install-claude.sh \
    && bash /tmp/install-claude.sh "${CLAUDE_VERSION}" \
    && cp -L /root/.local/bin/claude /usr/local/bin/claude \
    && chmod 755 /usr/local/bin/claude \
    && rm -rf /root/.claude /root/.local /tmp/install-claude.sh
RUN mkdir -p /home/apg/.claude /login && chown -R 1000:1000 /home/apg /login
ENV HOME=/home/apg CLAUDE_CONFIG_DIR=/home/apg/.claude DISABLE_AUTOUPDATER=1
USER 1000:1000
WORKDIR /workspace
CMD ["sleep", "infinity"]
