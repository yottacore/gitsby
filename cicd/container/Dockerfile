# Lint, build, test, leak check and demo tools for 'cicd.bash --container', pinned, so stages 1-4
# and the demo gif don't depend on what the host has installed. Sync, dogfood, remote
# tests and publish stay on the host.
#
# The versions come from config.bash as build args, and the tag hashes this file,
# the files it copies in, plus those args. It builds from cicd/. A version bump without its checksum here fails the build.
#
# Copyright © 2026 Jim Collier [ID: 2უNაɘ«҂թȹɤξπ๙¿ձϖ]
# SPDX-License-Identifier: MIT

FROM debian:trixie-slim@sha256:a29215f6a35e51e22adffa17f89e9d2ef06214e64a2bad10d765c46aea49f11f

# Apt reads the snapshot the base image was cut from, so a trixie point release can't
# move freetype or cairo under the demo gif. The base names it in a comment.
ARG APT_SNAP=20261005T000000Z
RUN sed -i -e "s|^URIs: http://deb.debian.org/debian-security|URIs: http://snapshot.debian.org/archive/debian-security/${APT_SNAP}|" \
		-e "s|^URIs: http://deb.debian.org/debian\$|URIs: http://snapshot.debian.org/archive/debian/${APT_SNAP}|" \
		-e 's|^Signed-By:|Check-Valid-Until: no\nSigned-By:|' /etc/apt/sources.list.d/debian.sources \
	&& ! grep -q deb.debian.org /etc/apt/sources.list.d/debian.sources

# The repo's guard, for the steps' folders. Each step works in a folder of its own under
# /tmp/gitsby, the build's own temp root and project folder, and removes it through the guard.
ARG HOST_TEMP=/tmp
ARG APP_NAME=gitsby
COPY utility/include/safe-rm.sh /usr/local/lib/gitsby/safe-rm.sh

# gcc is for go test -race, libicu and libgssapi for pwsh. The python and font
# packages are what the demo renderer draws with, and python3-venv holds ruff and pip-audit.
# Pillow isn't among them. It comes from the lock below, since trixie's has advisories
# fixed only upstream. Apt's lists go in the step's folder, so they leave through the guard.
# openssh-client is for the Go tests that run a real ssh. ssh won't start for a uid with no
# passwd entry, as the run's is here, so cicd.bash gives it one through libnss-wrapper.
RUN mkdir -p /tmp/gitsby/apt/partial \
	&& apt-get -o Dir::State::Lists=/tmp/gitsby/apt update \
	&& apt-get -o Dir::State::Lists=/tmp/gitsby/apt install -y --no-install-recommends \
		bash ca-certificates curl openssl xz-utils zstd unzip gcc libc6-dev \
		python3 python3-fonttools python3-gi python3-gi-cairo gir1.2-pango-1.0 python3-venv \
		fontconfig fonts-dejavu-core fonts-noto-color-emoji gifsicle \
		libicu76 libgssapi-krb5-2 openssh-client libnss-wrapper \
	&& . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/apt && rmdir /tmp/gitsby

# The demo's face. The emoji font above is Debian's, a different build from the one on
# b23, but the demo draws no emoji today, so the gif's bytes don't see it.
ARG MONASPACE_VER=1.400
ARG MONASPACE_SHA256=ab66d71be751495f679727332a3345597943bd4d7beebca03f5cde04bf994de7
RUN cd /tmp \
	&& curl -fsSLo m.zip "https://github.com/githubnext/monaspace/releases/download/v${MONASPACE_VER}/monaspace-static-v${MONASPACE_VER}.zip" \
	&& echo "${MONASPACE_SHA256}  m.zip" | sha256sum -c - \
	&& mkdir -p /usr/local/share/fonts/monaspace \
	&& unzip -j -q m.zip 'Static Fonts/Monaspace Argon/MonaspaceArgon-SemiBold.otf' -d /usr/local/share/fonts/monaspace \
	&& rm -f m.zip && fc-cache -f >/dev/null

# Python's lint and audit tools, in a venv of their own so the demo's libraries stay the only
# ones on the system python. The lock pins every wheel by hash. Its Pillow goes on the system
# python, next to Debian's gi and cairo, where the demo can import it, and so does PyYAML, for
# test.bash's workflow parse check. Apt installed neither, so pip's guard for Debian's own
# packages has nothing to guard there. Each version check here and below judges at awk's END,
# since sh has no pipefail and awk exits 0 on no input, which is what a missing tool prints.
ARG VER_ruff
ARG VER_pip_audit
ARG VER_Pillow
ARG VER_gifsicle
COPY container/requirements.txt /tmp/pytools.txt
RUN : "${VER_ruff:?}${VER_pip_audit:?}${VER_Pillow:?}${VER_gifsicle:?}" \
	&& grep -vE '^(pillow|pyyaml)==' /tmp/pytools.txt > /tmp/venv.txt \
	&& grep -E '^(pillow|pyyaml)==' /tmp/pytools.txt > /tmp/sys.txt \
	&& python3 -m venv /opt/pytools \
	&& /opt/pytools/bin/pip install -q --no-cache-dir --disable-pip-version-check --require-hashes --no-deps --only-binary=:all: -r /tmp/venv.txt \
	&& /opt/pytools/bin/pip --python /usr/bin/python3 install -q --no-cache-dir --disable-pip-version-check --root-user-action=ignore \
		--break-system-packages --require-hashes --no-deps --only-binary=:all: -r /tmp/sys.txt \
	&& ln -s /opt/pytools/bin/ruff /opt/pytools/bin/pip-audit /usr/local/bin/ \
	&& ruff --version | awk -v want="${VER_ruff}" 'NR==1 { v = $2 } END { if (v != want) { print "ruff " v; exit 1 } }' \
	&& pip-audit --version | awk -v want="${VER_pip_audit}" 'NR==1 { v = $2 } END { if (v != want) { print "pip-audit " v; exit 1 } }' \
	&& python3 -c "import PIL; assert PIL.__version__ == '${VER_Pillow}', PIL.__version__" \
	&& python3 -I -c 'import yaml' \
	&& gifsicle --version | awk -v want="${VER_gifsicle}" 'NR==1 { v = $NF } END { if (v != want) { print "gifsicle " v; exit 1 } }' \
	&& rm -f /tmp/pytools.txt /tmp/venv.txt /tmp/sys.txt

# git and strace are newer on the host than in trixie, and both change a spawn count.
# Same builds, from the snapshot archive.
ARG VER_git
ARG VER_strace
ARG GIT_SNAP=20250827T031115Z
ARG GIT_SHA256=f2e71e4d52cb2eb9d0b81119cd22d43c1aea4612d9cbd74efa634beebca49fc5
ARG GITMAN_SHA256=f13c223498607e18bc22121e4cbc3829d4a589a2711d6cf25a6848711180ca4b
ARG STRACE_SNAP=20260125T203410Z
ARG STRACE_SHA256=b0050028a886224ad1eba4d5f063443c5762e9503b18e13a13151c6961af9325
WORKDIR /tmp/gitsby/deb
RUN : "${VER_git:?}${VER_strace:?}" \
	&& snap=https://snapshot.debian.org/archive/debian \
	&& curl -fsSLo git.deb "${snap}/${GIT_SNAP}/pool/main/g/git/git_${VER_git}-1_amd64.deb" \
	&& curl -fsSLo git-man.deb "${snap}/${GIT_SNAP}/pool/main/g/git/git-man_${VER_git}-1_all.deb" \
	&& curl -fsSLo strace.deb "${snap}/${STRACE_SNAP}/pool/main/s/strace/strace_${VER_strace}+ds-2_amd64.deb" \
	&& printf '%s  %s\n' "${GIT_SHA256}" git.deb "${GITMAN_SHA256}" git-man.deb "${STRACE_SHA256}" strace.deb | sha256sum -c - \
	&& mkdir -p lists/partial \
	&& apt-get -o Dir::State::Lists=/tmp/gitsby/deb/lists update \
	&& apt-get -o Dir::State::Lists=/tmp/gitsby/deb/lists install -y --no-install-recommends ./git-man.deb ./git.deb ./strace.deb \
	&& cd / && . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/deb && rmdir /tmp/gitsby

ARG VER_go
ARG VER_shellcheck
ARG VER_markdownlint
ARG VER_PSScriptAnalyzer
ARG VER_staticcheck
ARG VER_golangci_lint
ARG VER_govulncheck
ARG VER_goversioninfo

# For the versions in config.bash on 20261201. Upstream shellcheck and PSGallery
# post no checksums, so those two are from the download.
ARG GO_SHA256=9849f4e04ee35303714e34fbc3ac8ab44ea3e448a95aa182f91e3b9b79c710ec
ARG SC_SHA256=8c3be12b05d5c177a04c29e3c78ce89ac86f1595681cab149b65b97c4e227198
ARG PSA_SHA256=14e634c828eb98efb9f40b2918ba90f139ed5eccdf663a2a747736d996995d60
# Only here for markdownlint-cli, which wants node 22.
ARG NODE_VER=22.23.2
ARG NODE_SHA256=d60acfe00a2932254bb0ad20e01b0d74397a0875595de719654b214f4b03f307
ARG PWSH_VER=7.6.6
ARG PWSH_SHA256=ddbc4a2d113bbd46d283cfedcbcd117a70caefd7673f41f2b4e0000badf103bc
# markdownlint-cli and every package under it, from the lock, each checked by its sha512.
COPY container/markdownlint/package.json container/markdownlint/package-lock.json /opt/markdownlint/

WORKDIR /tmp/gitsby/dl
RUN : "${VER_go:?}${VER_shellcheck:?}${VER_markdownlint:?}${VER_PSScriptAnalyzer:?}" \
	&& curl -fsSLo go.tgz "https://go.dev/dl/go${VER_go}.linux-amd64.tar.gz" \
	&& echo "${GO_SHA256}  go.tgz" | sha256sum -c - \
	&& tar -C /opt -xzf go.tgz \
	&& curl -fsSLo sc.txz "https://github.com/koalaman/shellcheck/releases/download/v${VER_shellcheck}/shellcheck-v${VER_shellcheck}.linux.x86_64.tar.xz" \
	&& echo "${SC_SHA256}  sc.txz" | sha256sum -c - \
	&& tar -C /usr/local/bin --strip-components=1 -xJf sc.txz "shellcheck-v${VER_shellcheck}/shellcheck" \
	&& curl -fsSLo node.txz "https://nodejs.org/dist/v${NODE_VER}/node-v${NODE_VER}-linux-x64.tar.xz" \
	&& echo "${NODE_SHA256}  node.txz" | sha256sum -c - \
	&& mkdir /opt/node && tar -C /opt/node --strip-components=1 -xJf node.txz \
	&& (cd /opt/markdownlint && PATH="/opt/node/bin:${PATH}" npm ci --ignore-scripts --omit=dev --no-fund --no-audit --cache /tmp/gitsby/dl/npm) \
	&& ln -s /opt/markdownlint/node_modules/.bin/markdownlint /usr/local/bin/markdownlint \
	&& PATH="/opt/node/bin:${PATH}" markdownlint --version | awk -v want="${VER_markdownlint}" 'NR==1 { v = $1 } END { if (v != want) { print "markdownlint " v; exit 1 } }' \
	&& curl -fsSLo pwsh.tgz "https://github.com/PowerShell/PowerShell/releases/download/v${PWSH_VER}/powershell-${PWSH_VER}-linux-x64.tar.gz" \
	&& echo "${PWSH_SHA256}  pwsh.tgz" | sha256sum -c - \
	&& mkdir /opt/pwsh && tar -C /opt/pwsh -xzf pwsh.tgz && chmod +x /opt/pwsh/pwsh \
	&& ln -s /opt/pwsh/pwsh /usr/local/bin/pwsh \
	&& curl -fsSLo psa.nupkg "https://www.powershellgallery.com/api/v2/package/PSScriptAnalyzer/${VER_PSScriptAnalyzer}" \
	&& echo "${PSA_SHA256}  psa.nupkg" | sha256sum -c - \
	&& psa="/usr/local/share/powershell/Modules/PSScriptAnalyzer/${VER_PSScriptAnalyzer}" \
	&& mkdir -p "${psa}" && unzip -q psa.nupkg -d "${psa}" -x '_rels/*' 'package/*' '[[]Content_Types].xml' PSScriptAnalyzer.nuspec \
	&& cd / && . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/dl && rmdir /tmp/gitsby

# Built by the toolchain above, from the module proxy and its checksum db.
WORKDIR /tmp/gitsby/go
RUN : "${VER_staticcheck:?}${VER_golangci_lint:?}${VER_govulncheck:?}${VER_goversioninfo:?}" \
	&& export GOTOOLCHAIN=local GOBIN=/usr/local/bin GOPATH=/tmp/gitsby/go/path GOCACHE=/tmp/gitsby/go/cache \
	&& /opt/go/bin/go install "honnef.co/go/tools/cmd/staticcheck@${VER_staticcheck}" \
	&& /opt/go/bin/go install "github.com/golangci/golangci-lint/v2/cmd/golangci-lint@${VER_golangci_lint}" \
	&& /opt/go/bin/go install "golang.org/x/vuln/cmd/govulncheck@${VER_govulncheck}" \
	&& /opt/go/bin/go install "github.com/josephspurrier/goversioninfo/cmd/goversioninfo@${VER_goversioninfo}" \
	&& cd / && . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/go && rmdir /tmp/gitsby

# --leakcheck's CodeQL: the Go-only bundle, CLI and query packs in one file. It adds about
# 400 MB to a 2.6 GB image, and stays here rather than in an image of its own, which would
# need its own tag, build and cleanup. The Python bundle goes over it. Every file the two share
# is the same, so that adds only Python's own packs, about 66 MB without its examples. Both
# sums are in config.bash, beside the version.
ARG VER_codeql
ARG CODEQL_SHA256
ARG CODEQL_PY_SHA256
WORKDIR /tmp/gitsby/cq
RUN : "${VER_codeql:?}${CODEQL_SHA256:?}${CODEQL_PY_SHA256:?}" \
	&& curl -fsSLo cq.tar.zst "https://github.com/github/codeql-action/releases/download/codeql-bundle-v${VER_codeql}/codeql-bundle-go-linux64.tar.zst" \
	&& curl -fsSLo cqpy.tar.zst "https://github.com/github/codeql-action/releases/download/codeql-bundle-v${VER_codeql}/codeql-bundle-python-linux64.tar.zst" \
	&& echo "${CODEQL_SHA256}  cq.tar.zst" | sha256sum -c - \
	&& echo "${CODEQL_PY_SHA256}  cqpy.tar.zst" | sha256sum -c - \
	&& tar -C /opt --zstd -xf cq.tar.zst \
	&& tar -C /opt --zstd -xf cqpy.tar.zst --exclude=codeql/qlpacks/codeql/python-examples \
	&& ln -s /opt/codeql/codeql /usr/local/bin/codeql \
	&& codeql version --format=terse | awk -v want="${VER_codeql}" 'NR==1 { v = $1 } END { if (v != want) { print "codeql " v; exit 1 } }' \
	&& cd / && . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/cq && rmdir /tmp/gitsby

# The real gh and glab the Go tests check gitsby's command lists against. Without them those tests skipped in every automated run (2026121520333405).
# The version checks get a throwaway HOME and a dead proxy, since glab's checks gitlab.com for an update and writes its config.
ARG VER_gh
ARG VER_glab
ARG GH_SHA256=83d5c2ccad5498f58bf6368acb1ab32588cf43ab3a4b1c301bf36328b1c8bd60
ARG GLAB_SHA256=e6b8bf7144cf4215a7a3e208ba049c27fb444d23aa28d738cc7ee990058cbb2f
WORKDIR /tmp/gitsby/gh
RUN : "${VER_gh:?}${VER_glab:?}" \
	&& curl -fsSLo gh.tgz "https://github.com/cli/cli/releases/download/v${VER_gh}/gh_${VER_gh}_linux_amd64.tar.gz" \
	&& curl -fsSLo glab.tgz "https://gitlab.com/gitlab-org/cli/-/releases/v${VER_glab}/downloads/glab_${VER_glab}_linux_amd64.tar.gz" \
	&& echo "${GH_SHA256}  gh.tgz" | sha256sum -c - \
	&& echo "${GLAB_SHA256}  glab.tgz" | sha256sum -c - \
	&& tar -C /usr/local/bin --no-same-owner --strip-components=2 -xzf gh.tgz "gh_${VER_gh}_linux_amd64/bin/gh" \
	&& tar -C /usr/local/bin --no-same-owner --strip-components=1 -xzf glab.tgz bin/glab \
	&& mkdir home && export HOME=/tmp/gitsby/gh/home GH_CONFIG_DIR=/tmp/gitsby/gh/home GLAB_CONFIG_DIR=/tmp/gitsby/gh/home HTTPS_PROXY=http://127.0.0.1:1 NO_PROXY= \
	&& gh --version | awk -v want="${VER_gh}" 'NR==1 { v = $3 } END { if (v != want) { print "gh " v; exit 1 } }' \
	&& glab --version | awk -v want="${VER_glab}" 'NR==1 { v = $NF } END { if (v != want) { print "glab " v; exit 1 } }' \
	&& cd / && . /usr/local/lib/gitsby/safe-rm.sh && fSafeRm /tmp/gitsby/gh && rmdir /tmp/gitsby

# Out of the last step's folder first, or the build makes it again.
WORKDIR /

# Runs as the caller's uid, which has no passwd entry. /cache takes the named volume,
# which copies this dir's mode when new, so anyone can write.
RUN mkdir -m 1777 /cache /cache/home
ENV PATH=/opt/go/bin:/opt/node/bin:${PATH} \
	HOME=/cache/home \
	GOTOOLCHAIN=local \
	GITSBY_CICD_IN_CONTAINER=1 \
	POWERSHELL_TELEMETRY_OPTOUT=1 \
	POWERSHELL_UPDATECHECK=Off \
	DOTNET_CLI_TELEMETRY_OPTOUT=1
