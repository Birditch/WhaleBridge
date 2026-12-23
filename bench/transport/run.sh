#!/bin/sh
# Runs transport experiments in throwaway containers and removes them again.
#
#   ./run.sh                      all experiments with the published settings
#   ./run.sh smoke                quick functional check
#   LANES=4 ROUNDS=3 ./run.sh matrix open
#
# LANES   client/server pairs working in parallel, needs about LANES/4 idle cores
#         (CPU and memory experiments always use one pair)
# ROUNDS  overrides the number of repetitions
# OUT     result directory, default docs/results/v0.3.0/transport
set -eu
cd "$(dirname "$0")"

# The shell parses a function completely before running it, so editing this file
# during a long experiment is harmless.
main() {
	LANES=${LANES:-12}
	OUT=${OUT:-../../docs/results/v0.3.0/transport}
	[ $# -gt 0 ] || set -- ping open matrix solo ablation fetch blackhole longcut roam flap flow cpu idle

	mkdir -p "$OUT" raw
	OUT=$(cd "$OUT" && pwd)
	WBT_RAW=$(cd raw && pwd -P)
	WBT_PROJECT=wbtransport-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
	WBT_IMAGE=$WBT_PROJECT:local
	export WBT_RAW WBT_PROJECT WBT_IMAGE

	cleanup() {
		trap - EXIT INT TERM
		docker compose down --volumes --remove-orphans --timeout 2 >/dev/null 2>&1 || true
		docker image rm "$WBT_IMAGE" >/dev/null 2>&1 || true
	}
	trap cleanup EXIT
	trap 'exit 130' INT TERM

	arch=$(docker version --format '{{.Server.Arch}}')
	CGO_ENABLED=0 GOOS=linux GOARCH=$arch go build -trimpath -o bin/transport .
	docker build --quiet --tag "$WBT_IMAGE" . >/dev/null
	docker compose up --detach --scale server="$LANES" --scale client="$LANES" >/dev/null 2>&1
	echo "project $WBT_PROJECT, $LANES lanes"
	bad=

	for exp in "$@"; do
		case $exp in
		matrix | solo | ablation | fetch) rounds=5 lanes=$LANES ;;
		blackhole) rounds=15 lanes=$LANES ;;
		longcut | roam) rounds=6 lanes=$LANES ;;
		flap) rounds=6 lanes=$LANES ;;
		open) rounds=5 lanes=$LANES ;;
		cpu) rounds=5 lanes=1 ;;
		idle) rounds=3 lanes=1 ;;
		flow) rounds=5 lanes=$LANES ;;
		calibrate) rounds=2 lanes=$LANES ;;
		*) rounds=1 lanes=$LANES ;;
		esac
		rounds=${ROUNDS:-$rounds}
		rm -f raw/"$exp".lane*
		echo "$exp: $rounds rounds on $lanes lanes, started $(date '+%H:%M:%S')"
		i=0
		while [ "$i" -lt "$lanes" ]; do
			docker compose exec --detach --index $((i + 1)) client sh -c \
				"/transport drive -exp $exp -rounds $rounds -lane $i -lanes $lanes -peer $WBT_PROJECT-server-$((i + 1)) >/out/$exp.lane$i.log 2>&1"
			i=$((i + 1))
		done
		# Detached lanes report through marker files, so a dropped Docker API
		# connection cannot abort a long experiment.
		while [ "$(ls raw/"$exp".lane*.done 2>/dev/null | wc -l)" -lt "$lanes" ]; do
			sleep 2
			[ "$(docker compose ps --quiet --status running client | wc -l)" -ge "$lanes" ] || { echo "$exp: containers are gone" >&2; exit 1; }
		done
		if [ "$(cat raw/"$exp".lane*.done | sort -u)" = ok ]; then
			echo "$exp: finished $(date '+%H:%M:%S')"
		else
			bad="$bad $exp"
			cat raw/"$exp".lane*.done >&2
		fi
	done
	go run . merge -raw raw -out "$OUT"
	[ -z "$bad" ] || { echo "failed:$bad" >&2; exit 1; }
}

main "$@"
exit
