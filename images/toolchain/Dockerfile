# The toolchain image of Kiln's own repo (ADR 0039): the official Playwright
# image, which holds Node.js, Chromium and WebKit with their system
# libraries, and Go copied in from the official Go image. Both are pinned by
# digest. Playwright's library below has the image's version, without which
# it cannot find the image's browsers. Change a pin by a card and record it
# in docs/dependencies.md. The build context is go.mod, go.sum and
# everything under images/toolchain/: a file this image needs goes there, or
# is go.mod or go.sum.
FROM mcr.microsoft.com/playwright:v1.65.2-noble@sha256:d25b33f3d4d72b7cdc149823ebe8ced8df5d9cd2ceb543cfc92e1bfac071d2e5

# Go as the Go image has it, with that image's environment, and its GOPATH
# writable by any user.
COPY --from=golang:1.27.4@sha256:6c84d962396dfb090cedb41e7ec9e9f979888641bb159a317a2bcb11c4f99bd5 /usr/local/go /usr/local/go
ENV GOLANG_VERSION=1.27.4 \
    GOPATH=/go \
    PATH=/go/bin:/usr/local/go/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin
RUN mkdir -p "$GOPATH/src" "$GOPATH/bin" && chmod -R 1777 "$GOPATH" && test "$(go env GOVERSION)" = go1.27.4

# Never download another toolchain, and never stamp a build from Git: the
# check runs with the network off and on a mounted copy that Git may not
# trust. The image has no C compiler, so cgo is off, as the core's own
# builds have it (ADR 0037).
ENV GOTOOLCHAIN=local \
    GOFLAGS=-buildvcs=false \
    CGO_ENABLED=0

# Kiln's layer makes its user with uid 1000 (images/run/), which Ubuntu's
# image gives to the user ubuntu.
RUN set -eu; \
    userdel ubuntu; \
    rm -rf /home/ubuntu; \
    if getent group ubuntu >/dev/null; then groupdel ubuntu; fi; \
    test -z "$(getent passwd 1000)"; \
    test -z "$(getent group 1000)"

# jq, for the tests of shell commands that parse JSON with it. The release's
# static binary, pinned by version and by the SHA-256 of each architecture's
# file, from that release's sha256sum.txt. A card that changes the pin takes
# both sums from there. It comes before the modules, so that a change of
# go.mod or go.sum does not download it again. Record the pin in
# docs/dependencies.md.
RUN set -eu; \
    arch=$(dpkg --print-architecture); \
    case "$arch" in \
        amd64) sum=b1c22172dd303f3be49e935aa56aa48a8b7a46e0bc838b4997d3bb451495870f ;; \
        arm64) sum=8b85c817833814ddca00a144c33705546355afccf0cf39b188f3cdb48b852309 ;; \
        *) echo "no jq pinned for the architecture '$arch'" >&2; exit 1 ;; \
    esac; \
    curl --fail --silent --show-error --location --output /tmp/jq \
        "https://github.com/jqlang/jq/releases/download/jq-1.8.2/jq-linux-$arch"; \
    echo "$sum  /tmp/jq" | sha256sum --check --strict -; \
    install --owner root --group root --mode 0755 /tmp/jq /usr/local/bin/jq; \
    rm /tmp/jq; \
    jq --version; \
    test "$(jq --version)" = jq-1.8.2

# Playwright's library for check/ui, from the lock file and its integrity
# sums, with no install script run. The version and the browsers are read
# with jq, so no code of the package runs here. It comes before the
# modules, so that a change of go.mod or go.sum does not fetch it again.
# Record the pin in docs/dependencies.md.
COPY images/toolchain/package.json images/toolchain/package-lock.json /opt/kiln-ui/
RUN set -eu; \
    cd /opt/kiln-ui; \
    npm ci --ignore-scripts --no-audit --no-fund; \
    rm -rf /root/.npm; \
    core=node_modules/playwright-core; \
    test "$(jq -r .version "$core/package.json")" = 1.65.2; \
    for b in $(jq -r '.browsers[] | select(.name == "chromium" or .name == "webkit") | "\(.name)-\(.revision)"' "$core/browsers.json"); do \
        test -d "/ms-playwright/$b" || { echo "the image has no /ms-playwright/$b for playwright-core 1.65.2" >&2; exit 1; }; \
    done
ENV NODE_PATH=/opt/kiln-ui/node_modules

# The modules of go.mod and go.sum come with the image, so that the check finds
# them with the network off. The copies are removed, and the proxy is turned off
# afterwards: a module the image lacks fails with "module lookup disabled", not
# with a network error. The build context is these four files and this one.
COPY go.mod go.sum /tmp/modules/
RUN cd /tmp/modules && go mod download && rm -rf /tmp/modules
ENV GOPROXY=off
