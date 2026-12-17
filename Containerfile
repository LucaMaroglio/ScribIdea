# Image of ScribIdea. Build: podman build -t scribidea .   (or docker build -f Containerfile)
FROM docker.io/library/golang:1.27-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=container
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o /out/scribidea ./cmd/scribidea \
 && sh packaging/licenses.sh > /out/third-party-licenses.txt \
 && cp LICENSE /out/ \
 && mkdir /out/data

# Includes only CA certificates, time zones and an unprivileged user (65532).
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/scribidea /usr/bin/scribidea
COPY --from=build /out/third-party-licenses.txt /out/LICENSE /usr/share/doc/scribidea/
COPY packaging/container/config.yaml /etc/scribidea/config.yaml
COPY --from=build --chown=65532:65532 /out/data /data
VOLUME /data
WORKDIR /data
EXPOSE 8080 8081
ENTRYPOINT ["/usr/bin/scribidea"]
CMD ["serve"]
