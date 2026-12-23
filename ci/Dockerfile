# Environnement d'analyse de MailStone Notify Verify (ci/Jenkinsfile.security) :
# Ubuntu 22.04, comme les machines qui construisent les binaires publiés
# (.github/workflows/release.yml) ; la chaîne Go de ces binaires (dernière
# version corrective de la branche de la directive « go » de go.mod, que
# release.yml prend avec « check-latest »), vérifiée par son SHA-256 publié ;
# les en-têtes GTK 3 / WebKitGTK 4.1, pour que govulncheck charge le code cgo
# de la version Linux avec les mêmes étiquettes.
#
# Le binaire Linux publié est amd64. Sur un hôte amd64, les en-têtes sont
# installés nativement. Sur un hôte arm64, ce sont les en-têtes amd64 et un
# compilateur croisé (multiarch).
#
# L'image de base est épinglée par étiquette et empreinte (index multi-arch,
# amd64 et arm64), comme dans mailstone-signer et mailstone-verifier.
# Mettre à jour les deux ensemble.
FROM ubuntu:22.04@sha256:9abcaffc92a5279fff3a6a41635c0800ea33e528425fb389658806476e7defde

# Même branche que la directive « go » de go.mod (sinon le Jenkinsfile échoue) ;
# dernière version corrective, comme les binaires publiés. Mettre à jour avec
# chaque correctif de Go.
ARG GO_VERSION=1.26.12
ARG GO_SHA256_AMD64=625e6b3f7170876645a980a9c5813c1bba8b3182ba2d06f002b8dcbb599b9f1f
ARG GO_SHA256_ARM64=f9d17b1a3568a74cf5ff519f43de64dd6b90460fb0fc875324b3df8aba991428

RUN apt-get update \
 && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
      build-essential pkg-config ca-certificates curl git \
 && rm -rf /var/lib/apt/lists/*

RUN set -eux; arch=$(dpkg --print-architecture); \
    if [ "$arch" = amd64 ]; then \
      apt-get update; \
      DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends libgtk-3-dev libwebkit2gtk-4.1-dev; \
    else \
      dpkg --add-architecture amd64; \
      sed -i "s/^deb /deb [arch=$arch] /" /etc/apt/sources.list; \
      for suite in jammy jammy-updates jammy-security; do \
        echo "deb [arch=amd64] http://archive.ubuntu.com/ubuntu $suite main universe" >> /etc/apt/sources.list; \
      done; \
      apt-get update; \
      DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        gcc-x86-64-linux-gnu libc6-dev-amd64-cross libgtk-3-dev:amd64 libwebkit2gtk-4.1-dev:amd64; \
    fi; \
    rm -rf /var/lib/apt/lists/*

RUN set -eux; arch=$(dpkg --print-architecture); \
    case "$arch" in amd64) sum=$GO_SHA256_AMD64 ;; arm64) sum=$GO_SHA256_ARM64 ;; *) echo "unsupported $arch"; exit 1 ;; esac; \
    curl -fsSLo /tmp/go.tgz "https://go.dev/dl/go${GO_VERSION}.linux-${arch}.tar.gz"; \
    echo "${sum}  /tmp/go.tgz" | sha256sum -c -; \
    tar -C /usr/local -xzf /tmp/go.tgz; \
    rm /tmp/go.tgz

ENV PATH=/usr/local/go/bin:$PATH \
    GOTOOLCHAIN=local \
    GOFLAGS=-buildvcs=false
