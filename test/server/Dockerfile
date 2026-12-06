# Use a small Node.js runtime for the test server.
FROM node:22-bookworm-slim
COPY --from=oven/bun:1 /usr/local/bin/bun /usr/local/bin/bun

# Set the application working directory.
WORKDIR /app

# Copy the manifest before installing production dependencies.
COPY package.json ./
# Install runtime dependencies without generating a lockfile.
RUN bun install --omit=dev --no-package-lock

# Copy the server source into the image.
COPY src ./src

# Start the test server when the container launches.
CMD ["bun", "start"]
