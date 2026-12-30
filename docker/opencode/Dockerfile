FROM node:24

RUN apt-get update && apt-get install -y --no-install-recommends ca-certificates curl clangd cppcheck git file iputils-ping man-db groff-base procps python3-pip ripgrep strace time traceroute chromium fonts-liberation texlive-latex-base texlive-latex-recommended tini && rm -rf /var/lib/apt/lists/*

# Pinned ShellCheck 0.12.0 from upstream. Debian bookworm's apt only has 0.9.0,
# whose data-flow analysis can grow to gigabytes on large scripts; 0.12.0 has
# --extended-analysis=false/local. The /usr/local/bin/shellcheck wrapper copied
# from bin/ below also bounds RSS/time as a backstop.
RUN mkdir -p /usr/local/libexec \
 && curl -fsSL https://github.com/koalaman/shellcheck/releases/download/v0.12.0/shellcheck-v0.12.0.linux.x86_64.tar.gz -o /tmp/shellcheck.tar.gz \
 && echo "11b3672390576d2dc9d7172d52d51a90f917100b07e0f840a1a96bcc6bc9294e  /tmp/shellcheck.tar.gz" | sha256sum -c - \
 && tar -xzf /tmp/shellcheck.tar.gz -C /tmp \
 && install -m 755 /tmp/shellcheck-v0.12.0/shellcheck /usr/local/libexec/shellcheck \
 && rm -rf /tmp/shellcheck.tar.gz /tmp/shellcheck-v0.12.0 \
 && /usr/local/libexec/shellcheck --version

# Native prototype + host toolchain: Rust, Wayland/X11/xkbcommon +
# fontconfig/freetype/harfbuzz dev libraries, sqlite3 (logic-go cgo store),
# wayland-protocols and headless weston for direct-Wayland host tests, and
# mold for fast incremental links.
RUN apt-get update && apt-get install -y --no-install-recommends mold lld libwayland-dev libxkbcommon-dev libxkbcommon-x11-dev libx11-dev libxcb1-dev libxcb-render0-dev libxcb-shape0-dev libxcb-xfixes0-dev libxcursor-dev libxrandr-dev libxi-dev libfontconfig1-dev libfreetype-dev libharfbuzz-dev libsqlite3-dev wayland-protocols weston pkg-config && rm -rf /var/lib/apt/lists/*

# sccache shares compiled Rust dependency artifacts across the native worktrees'
# separate target directories (native/.cargo/rustc-wrapper.sh uses it when
# present and falls back to plain rustc on a host without it).
RUN SCCACHE_VERSION=0.21.0 \
 && curl -fsSL "https://github.com/mozilla/sccache/releases/download/v${SCCACHE_VERSION}/sccache-v${SCCACHE_VERSION}-x86_64-unknown-linux-musl.tar.gz" -o /tmp/sccache.tar.gz \
 && tar -xzf /tmp/sccache.tar.gz -C /tmp \
 && install -m 755 "/tmp/sccache-v${SCCACHE_VERSION}-x86_64-unknown-linux-musl/sccache" /usr/local/bin/sccache \
 && rm -f /tmp/sccache.tar.gz && rm -rf "/tmp/sccache-v${SCCACHE_VERSION}-x86_64-unknown-linux-musl" \
 && sccache --version

# gersemi is gvmd's CMake formatter.  clang-format is pinned to the version
# gvm-libs' CI checks with (ubuntu-26.04 ships 21.1.6); Debian's is 14 and
# disagrees, so let the wheel's binary in /usr/local/bin be the one on PATH.
RUN pip3 install --break-system-packages --no-cache-dir clang-format==21.1.6 gersemi

COPY docker/opencode/opencode-version.json /tmp/opencode-version.json
RUN OPENCODE_VERSION=$(node -p "require('/tmp/opencode-version.json').version") \
 && test -n "$OPENCODE_VERSION" \
 && curl -fsSL https://opencode.ai/v2/install | bash -s -- --version "$OPENCODE_VERSION" --no-modify-path \
 && mv /root/.opencode/bin/opencode /usr/local/bin/opencode \
 && chmod 755 /usr/local/bin/opencode \
 && rm -f /tmp/opencode-version.json

# Rename the base image's node user (uid 1000) to matt and give it the same home
# as the host user. Bind mounts already arrive as uid 1000, so ownership is
# unchanged; the point is that ~/src/... resolves the same inside and out.
# /home/node is kept as a symlink so older scripts that hardcode it still work.
RUN groupmod -n matt node \
 && usermod -l matt -d /home/matt -m node \
 && rm -rf /home/node \
 && ln -s /home/matt /home/node

# Headless render helper: system Chromium + puppeteer-core (see tools/render.mjs)
COPY docker/opencode/tools /home/matt/tools
RUN npm install --prefix /home/matt/tools --omit=dev

# Named commands for the scripts an agent is expected to run, so it never has to
# find a path first (a repo's bin/ is not on PATH)
COPY docker/opencode/bin /usr/local/bin

# Global skill so agents discover the render helper in every session
COPY docker/opencode/skills /home/matt/.config/opencode/skills

# Agent definitions are not baked: a chat mounts the working repo's agents/
# at ~/.config/opencode/agent (bin/trich-mounts.mjs), so editing an agent
# needs neither an image rebuild nor a checkout copy per clone.

# Global rules so every session knows the agent cannot push
COPY docker/opencode/global-AGENTS.md /home/matt/.config/opencode/AGENTS.md

# Global plugins: no background shell commands (keeps blocking calls visible),
# no session relocation (worktrees are worked in by absolute path)
COPY docker/opencode/plugin /home/matt/.config/opencode/plugin

RUN mkdir -p /home/matt/.local/share/opencode /opt/trich/bin \
 && chown -R matt:matt /home/matt/.local /home/matt/tools /home/matt/.config /opt/trich

# Go 1.27.5 for the Trich Go logic/context service (logic-go Makefile and the
# launcher default to /home/matt/tools/m2/go/bin/go). Keep it in the image
# so a container restart/rebuild does not lose the toolchain.
RUN mkdir -p /home/matt/tools/m2 \
 && curl -fsSL https://go.dev/dl/go1.27.5.linux-amd64.tar.gz -o /tmp/go1.27.5.linux-amd64.tar.gz \
 && echo "174b28eaedab04ef98bf14ee72d24122d14f66fcde618c76028b61d9f88fff91  /tmp/go1.27.5.linux-amd64.tar.gz" | sha256sum -c - \
 && tar -C /home/matt/tools/m2 -xzf /tmp/go1.27.5.linux-amd64.tar.gz \
 && rm -f /tmp/go1.27.5.linux-amd64.tar.gz \
 && chown -R matt:matt /home/matt/tools/m2 \
 && /home/matt/tools/m2/go/bin/go version

ENV HOME=/home/matt
ENV CARGO_HOME=/home/matt/.cargo
ENV RUSTUP_HOME=/home/matt/.rustup
ENV PATH=/home/matt/tools/m2/go/bin:/home/matt/.cargo/bin:$PATH
USER matt
RUN curl --proto '=https' --tlsv1.2 -sSf https://sh.rustup.rs | sh -s -- -y --profile minimal --default-toolchain stable --no-modify-path && rustc --version && cargo --version
RUN git config --global core.excludesFile /home/matt/.gitignore

# Subsession helper client. @opencode/client is installed from the pinned npm
# dependency rather than vendored into git; keep this late so package bumps do
# not invalidate the OS/toolchain layers above.
COPY --chown=matt:matt docker/opencode/package.json docker/opencode/package-lock.json /opt/trich/
COPY --chown=matt:matt bin/trich-subsession.mjs bin/trich-subsession-lib.mjs /opt/trich/bin/
RUN npm ci --prefix /opt/trich --omit=dev --ignore-scripts --no-audit --no-fund \
      --cache /tmp/trich-npm-cache \
 && rm -rf /tmp/trich-npm-cache

WORKDIR /home/matt

# tini as PID 1 reaps adopted orphans (weston/electron/test helpers) so the
# container does not exhaust --pids-limit with PID 1 zombies. Default runs keep
# this entrypoint without runtime --init (no double init). Any run that
# overrides --entrypoint must pass runtime --init, which also works with custom
# images lacking tini.
ENTRYPOINT ["/usr/bin/tini", "--", "opencode"]
