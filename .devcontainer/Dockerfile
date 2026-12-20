# Development container for 7codagents-orch.
# Provides Go, Git and bubblewrap for the repository checks and the opt-in
# isolation boundary. Agent CLIs and credentials are operator-provided and
# never baked into this image.
FROM golang:1.24-bookworm

RUN apt-get update \
 && apt-get install -y --no-install-recommends bubblewrap ca-certificates git \
 && rm -rf /var/lib/apt/lists/* \
 && git config --system --add safe.directory /workspaces/7codagents-orch

WORKDIR /workspaces/7codagents-orch
