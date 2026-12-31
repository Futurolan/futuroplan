# Versions are pinned, except the Debian packages at the end: they receive the
# security fixes published at the time of the build.
FROM node:26.15.1-slim@sha256:a74d637856659a6f5bb7e8e815a0c9c0be1901711ae0d0279c1e8a53e8d0c27e AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY CHANGELOG.md /src/
COPY web ./
RUN npm run build

FROM golang:1.27.5@sha256:3e9fdd830830e9c6005d172aefd8a14aa1fd193c9975c6cb244b7810173f6d1a AS backend
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist web/dist
ARG VERSION=dev
RUN CGO_ENABLED=0 GOFLAGS=-p=3 go build -trimpath -ldflags="-s -w -X main.version=$VERSION" -o /futuroplan ./cmd/futuroplan
# Their licences ask for this text to come with the binary.
RUN mkdir /licenses && cp /usr/local/go/LICENSE /licenses/go \
	&& go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}} {{.Dir}}{{end}}{{end}}' ./cmd/futuroplan | sort -u | while read -r path dir; do \
		cat "$dir"/LICENSE* > "/licenses/$(echo "$path" | tr / _)" || exit 1; \
	done

# Debian and not an empty image: Poppler and libvips convert the plans. The
# fonts replace those that a PDF does not embed. The certificates let the two
# instances and the push services recognise each other.
FROM debian:13-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
RUN apt-get update \
	&& apt-get install --yes --no-install-recommends ca-certificates poppler-utils libvips-tools fonts-liberation \
	&& rm -rf /var/lib/apt/lists/*
COPY --from=backend /futuroplan /usr/local/bin/futuroplan
COPY --from=backend /licenses /usr/share/doc/futuroplan/licenses
# A new volume mounted on /data takes the owner of this directory.
RUN install -d -o 10001 -g 10001 -m 700 /data
USER 10001:10001
ENV FUTUROPLAN_DATA=/data FUTUROPLAN_ADDR=0.0.0.0:8080
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --start-interval=1s CMD ["futuroplan", "healthcheck"]
# Links the package to the repository on GitHub.
LABEL org.opencontainers.image.source=https://github.com/Futurolan/futuroplan \
	org.opencontainers.image.description="Supervision réseau sur plan, pour les LAN Parties de FuturoLAN"
ENTRYPOINT ["futuroplan"]
CMD ["serve"]
