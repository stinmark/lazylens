#!/usr/bin/env fish
#
# Local PulsePipe pipeline runner for fish shell.
# Run from tools/:  fish run.fish --urls "$TARGETS" --no-geo
#
# All settings come from flags or the tools' environment variables
# (PINGCHECK_URLS, PINGCHECK_TIMEOUT, PINGCHECK_CONCURRENCY,
#  HEALTHGUARD_MAX_MS, HEALTHGUARD_EXPECTED_STATUS, WEBHOOK_URL,
#  DIGESTBOT_NO_GEO); no targets, paths, or infrastructure are hardcoded.

set -l root (path dirname (path resolve (status --current-filename)))
set -l ping_args
set -l guard_args
set -l bot_args
set -l show_json 0
set -l include_healthy 1

function usage
    echo "Usage: fish run.fish [options]"
    echo ""
    echo "pingcheck:  --urls LIST | --file PATH | --stdin | --timeout DUR | --concurrency N"
    echo "healthguard: --max-ms MS | --expected-status CODE | --include-healthy"
    echo "digestbot:  --webhook URL | --no-geo"
    echo "runner:     --incidents-only (hide healthy targets) | --show-json (raw JSON on stderr)"
    echo "other:      --version | --help"
    echo ""
    echo "Environment fallbacks: PINGCHECK_URLS, PINGCHECK_TIMEOUT, PINGCHECK_CONCURRENCY,"
    echo "HEALTHGUARD_MAX_MS, HEALTHGUARD_EXPECTED_STATUS, WEBHOOK_URL, DIGESTBOT_NO_GEO=1"
end

while set -q argv[1]
    set -l opt $argv[1]
    set -l val ""
    set -l has_val 0
    if string match -q '*=*' -- $opt
        set -l parts (string split -m 1 = -- $opt)
        set opt $parts[1]
        set val $parts[2]
        set has_val 1
    end

    switch $opt
        case --help -h
            usage
            exit 0
        case --version
            echo dev
            exit 0
        case --stdin
            set -a ping_args "--stdin"
            set -e argv[1]
        case --no-geo
            set -a bot_args "--no-geo"
            set -e argv[1]
        case --show-json
            set show_json 1
            set -e argv[1]
        case --show-healthy
            # default behavior; kept as an alias for backwards compatibility
            set -e argv[1]
        case --incidents-only
            set include_healthy 0
            set -e argv[1]
        case --urls --file --timeout --concurrency --max-ms --expected-status --webhook
            if test $has_val -eq 0
                if not set -q argv[2]
                    echo "run.fish: missing value for $opt" >&2
                    exit 1
                end
                set val $argv[2]
                set -e argv[1 2]
            else
                set -e argv[1]
            end
            switch $opt
                case --urls --file --timeout --concurrency
                    set -a ping_args $opt $val
                case --max-ms --expected-status
                    set -a guard_args $opt $val
                case --webhook
                    set -a bot_args $opt $val
            end
        case '*'
            echo "run.fish: unknown option: $opt" >&2
            usage >&2
            exit 1
    end
end

if test $include_healthy -eq 1
    set -a guard_args "--include-healthy"
end

if set -q DIGESTBOT_NO_GEO; and test "$DIGESTBOT_NO_GEO" = "1"
    if not contains -- "--no-geo" $bot_args
        set -a bot_args "--no-geo"
    end
end

if test $show_json -eq 1
    begin
        cd $root/pingcheck
        go run . $ping_args
    end | tee /dev/stderr | begin
        cd $root/healthguard
        go run . $guard_args
    end | begin
        cd $root/digestbot
        env PYTHONPATH=src python3 -m pulsepipe_digestbot $bot_args
    end
else
    begin
        cd $root/pingcheck
        go run . $ping_args
    end | begin
        cd $root/healthguard
        go run . $guard_args
    end | begin
        cd $root/digestbot
        env PYTHONPATH=src python3 -m pulsepipe_digestbot $bot_args
    end
end
exit $status
