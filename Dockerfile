# The image and the release archives (docs/design/release.md).
#
#   docker build -t webb .                            the image, for this machine
#   docker build --target archives --output dist .    the archives, for every platform

# Go compiles for every platform on the machine's own.
FROM --platform=$BUILDPLATFORM golang:1.27-trixie@sha256:9e90ede802d84ae4c908cea5ebd9751386bd5c925d94e51c45b38844341e4e50 AS source
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION

FROM source AS program
ARG TARGETOS TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH make build VERSION="$VERSION" \
	&& packaging/licenses.sh > LICENSES.txt

FROM source AS packed
RUN packaging/archives.sh "$VERSION"

FROM scratch AS archives
COPY --from=packed /src/dist /

FROM debian:trixie-slim@sha256:faa19aad47c2bab02ff384beff2e98af8a452d6a089015a639b502e123d48979
# Debian's packages are those of the day of the build: a pinned Chromium would be one
# with known holes a few weeks later. Mesa's drivers and the compiler they bring, a quarter
# of the image, are for a graphics card, and Chromium draws without one here.
RUN apt-get update \
	&& apt-get upgrade --yes \
	&& apt-get install --yes --no-install-recommends \
		ca-certificates \
		chromium-headless-shell \
		fonts-liberation \
		fonts-noto-cjk \
		fonts-noto-color-emoji \
		fonts-noto-core \
		tini \
	&& rm -rf /usr/lib/*/libLLVM.so* /usr/lib/*/libgallium-*.so /usr/lib/*/libz3.so* \
	&& rm -rf /var/lib/apt/lists/* /var/cache/apt/* /var/log/apt /var/log/dpkg.log \
	&& useradd --uid 10001 --create-home webb \
	&& install --directory --owner webb --group webb --mode 700 /data
COPY --from=program /src/webb /usr/local/bin/
COPY --from=program /src/LICENSE /src/LICENSES.txt /usr/share/doc/webb/
# The program itself, since the script of that name in /usr/bin does not pass a signal on.
ENV WEBB_BROWSER_PATH=/usr/lib/chromium/chromium-headless-shell
LABEL org.opencontainers.image.source=https://github.com/gotry-io/webb \
	org.opencontainers.image.description="Reads web pages and sites as Markdown, once or continuously" \
	org.opencontainers.image.licenses=Apache-2.0
USER webb
WORKDIR /data
VOLUME /data
EXPOSE 9322
HEALTHCHECK --interval=30s --timeout=5s --start-period=30s --start-interval=1s \
	CMD ["bash", "-c", "exec 3<>/dev/tcp/127.0.0.1/9322 && printf 'GET /health HTTP/1.0\\r\\n\\r\\n' >&3 && grep -q '\"ok\"' <&3"]
# Chromium leaves processes behind that nobody but the first one of a container can end.
ENTRYPOINT ["tini", "--", "webb"]
CMD ["serve", "--listen", "0.0.0.0:9322", "--data", "/data"]
