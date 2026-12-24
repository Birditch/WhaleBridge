# The programs scripts/repo.sh and scripts/msi.sh need, for computers that lack them. The scripts
# build and use this by themselves; nothing of it is distributed.
FROM debian:trixie-slim
RUN apt-get update -qq \
 && apt-get install -y -qq --no-install-recommends apt-utils createrepo-c gnupg gzip rpm msitools wixl >/dev/null \
 && rm -rf /var/lib/apt/lists/*
