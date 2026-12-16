ARG UBUNTU_VERSION=24.04
FROM ubuntu:${UBUNTU_VERSION}

# The minimal images may not have a CA bundle before the first APT invocation.
COPY ca-certificates.crt /usr/local/share/pizduk-ci/ca-certificates.crt

RUN set -eu; \
    for source in /etc/apt/sources.list /etc/apt/sources.list.d/*.sources; do \
        if [ -f "$source" ]; then \
            sed -i -e 's|http://archive.ubuntu.com/ubuntu|https://archive.ubuntu.com/ubuntu|g' \
                -e 's|http://security.ubuntu.com/ubuntu|https://security.ubuntu.com/ubuntu|g' "$source"; \
        fi; \
    done; \
    printf '%s\n' 'Acquire::https::CaInfo "/usr/local/share/pizduk-ci/ca-certificates.crt";' \
        > /etc/apt/apt.conf.d/60-pizduk-ci-https
