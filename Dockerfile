# SUDOSOC ARGUS: static binary, no shell, non-root. Build: docker build -t argus .
# Run the web UI:  docker run --rm -p 127.0.0.1:8080:8080 -v argus-data:/data argus
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags="-s -w -buildid=" -o /out/argus ./cmd/argus
RUN mkdir -p /out/data/cases /out/data/settings

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/argus /argus
# /data must exist and belong to the non-root user (65532), or a named volume is root-owned and saving cases fails
COPY --from=build --chown=65532:65532 /out/data /data
ENV ARGUS_CASES=/data/cases ARGUS_SETTINGS_DIR=/data/settings ARGUS_HISTORY=/data/history.json
VOLUME /data
EXPOSE 8080
# 0.0.0.0 is inside the container only; publish the port on 127.0.0.1 as above. A random access token is printed at start-up.
ENTRYPOINT ["/argus"]
CMD ["-web", "0.0.0.0:8080"]
