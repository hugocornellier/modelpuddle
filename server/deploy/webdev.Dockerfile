FROM {base_image}
RUN apt-get update && apt-get install -y --no-install-recommends patch && rm -rf /var/lib/apt/lists/*
WORKDIR /work/repo
COPY repo/package.json repo/package-lock.json ./
RUN npm ci && chown -R 10001:10001 /work
COPY --chown=10001:10001 repo/ ./
USER 10001:10001
