FROM golang:1.24-bookworm

RUN apt-get update && apt-get install -y \
    python3 \
    python3-pip \
    git \
    curl \
    ca-certificates \
    nodejs \
    npm \
    && rm -rf /var/lib/apt/lists/*

RUN npm install -g opencode-ai

WORKDIR /app

COPY factory.py .

# Create an unprivileged user
RUN useradd -m -s /bin/bash factoryuser

# Prepare directories for generated code and reports
RUN mkdir -p /app/workspace /app/reports \
    && chown -R factoryuser:factoryuser /app

# Switch to the unprivileged user
USER factoryuser

# Configure the non-root user's home
ENV HOME=/home/factoryuser

# Install Hermes as factoryuser
RUN curl -fsSL https://hermes-agent.nousresearch.com/install.sh | bash

# Make Hermes available
ENV PATH="/home/factoryuser/.local/bin:${PATH}"

CMD ["python3", "factory.py", "--help"]