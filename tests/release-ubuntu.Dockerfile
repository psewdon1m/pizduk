ARG UBUNTU_VERSION=24.04
FROM ubuntu:${UBUNTU_VERSION}
ARG UBUNTU_APT_SNAPSHOT

# The minimal images may not have a CA bundle before the first APT invocation.
COPY ca-certificates.crt /usr/local/share/pizduk-ci/ca-certificates.crt

RUN set -eu; \
    archive=https://archive.ubuntu.com/ubuntu; \
    security=https://security.ubuntu.com/ubuntu; \
    if [ -n "$UBUNTU_APT_SNAPSHOT" ]; then \
        snapshot="https://snapshot.ubuntu.com/ubuntu/$UBUNTU_APT_SNAPSHOT/"; \
        archive="$snapshot $archive"; \
        security="$snapshot $security"; \
        printf '%s\n' 'Package: *' 'Pin: origin "snapshot.ubuntu.com"' 'Pin-Priority: 990' \
            > /etc/apt/preferences.d/60-pizduk-snapshot; \
    fi; \
    for source in /etc/apt/sources.list /etc/apt/sources.list.d/*.sources; do \
        if [ -f "$source" ]; then \
            sed -i -e "s|https\?://archive.ubuntu.com/ubuntu|$archive|g" \
                -e "s|https\?://security.ubuntu.com/ubuntu|$security|g" "$source"; \
        fi; \
    done; \
    printf '%s\n' 'Acquire::https::CaInfo "/usr/local/share/pizduk-ci/ca-certificates.crt";' \
        > /etc/apt/apt.conf.d/60-pizduk-ci-https; \
    if [ -n "$UBUNTU_APT_SNAPSHOT" ]; then \
        apt-get -o APT::Update::Error-Mode=any -qq update; \
    fi
