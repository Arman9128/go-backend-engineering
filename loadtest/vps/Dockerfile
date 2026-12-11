# One container plays one VPS: PostgreSQL, Redis and the API share the
# container's CPU and memory limits, as they would share a small server.
FROM postgres:18

RUN apt-get update \
    && apt-get install -y --no-install-recommends redis-server \
    && rm -rf /var/lib/apt/lists/*

# run.sh copies the up migrations here; the image applies them on first
# start, in file name order.
COPY migrations/ /docker-entrypoint-initdb.d/
COPY task-api /usr/local/bin/task-api
COPY start.sh /usr/local/bin/start-vps

ENTRYPOINT ["start-vps"]
