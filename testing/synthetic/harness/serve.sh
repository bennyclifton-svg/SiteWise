#!/usr/bin/env bash
# Run a separate SiteWise for the synthetic harness, from bash on this host.
#
#   bash testing/synthetic/harness/serve.sh            # start (builds first)
#   bash testing/synthetic/harness/serve.sh stop
#   bash testing/synthetic/harness/serve.sh fresh      # stop, drop and recreate sitewise_synth, then start
#   bash testing/synthetic/harness/serve.sh fresh mail # as fresh, with mail sent to a local SMTP sink
#
# Mail (the tender simulation, layer 3): `mail` starts harness/smtp_sink.py
# on 127.0.0.1:2525, saving each message as .eml in $SITEWISE_SINK_DIR
# (default .tools/synth-mail), and starts the server with SITEWISE_MAIL_SEND=1
# and SITEWISE_SMTP_ADDR at the sink. The sink offers no STARTTLS and the
# server's sender uses TLS only when offered, so nothing leaves loopback.
# A free organisation sends 10 messages a day from an account a week old
# (internal/httpapi/transmittals.go), fewer than one tender of six firms
# needs; so mail mode gives the harness a placeholder Stripe key (never
# used: nothing in the run reaches Stripe) and puts the dev organisation on
# the team plan with the operator's `set-plan` command (FINDINGS F59).
#
# From a worktree with no .env or .tools of its own:
#   SITEWISE_HARNESS_ENV=<path to .env>          the Jev key and the rest
#   SITEWISE_HARNESS_PG_TOOLS=<path to .tools>   where pgsql-dist and pgdata are
#
# Why separate: /dev/login signs in to the one "Local dev" organisation,
# which holds the owner's real projects. This instance uses its own
# database (sitewise_synth) and file store, on 127.0.0.1:8091, so test
# projects never mix with real ones. Postgres is the dev cluster on 5433
# (started here if it is down). Live Jev: the key comes from .env, as in
# tools/dev.ps1, and is never printed.
#
# Why fresh: the firm directory is organisation-wide, so firms read in
# earlier runs are matched again in later ones (FINDINGS F37). A fresh
# database gives a run an empty organisation. The file store is content
# addressed and left as it is.
set -euo pipefail
ROOT="$(cd "$(dirname "$0")/../../.." && pwd)"
TOOLS="$ROOT/.tools"
ADDR=127.0.0.1:8091
EXE="$TOOLS/sitewise-synth.exe"
PIDFILE="$TOOLS/synth-server.pid"
LOG="$TOOLS/synth-server.log"
DB=sitewise_synth  # only this harness database is ever dropped
PG_TOOLS="${SITEWISE_HARNESS_PG_TOOLS:-$TOOLS}"
PGBIN="$PG_TOOLS/pgsql-dist/pgsql/bin"
ENV_FILE="${SITEWISE_HARNESS_ENV:-$ROOT/.env}"
SINK_PORT="${SITEWISE_SINK_PORT:-2525}"
SINK_DIR="${SITEWISE_SINK_DIR:-$TOOLS/synth-mail}"
SINK_PIDFILE="$TOOLS/synth-sink.pid"
DEV_ORG=de7e1000-0000-4000-8000-000000000001  # internal/httpapi/devlogin.go
MODE="" MAIL=""
for arg in "$@"; do
  case "$arg" in
    stop|fresh) MODE="$arg" ;;
    mail) MAIL=1 ;;
    *) echo "usage: serve.sh [stop|fresh] [mail]"; exit 2 ;;
  esac
done

# The pid file holds the Windows pid: `$!` in Git Bash is an MSYS pid that
# taskkill does not know, which once left an old build serving :8091.
stop_server() {
  if [[ -f "$PIDFILE" ]]; then
    taskkill //PID "$(cat "$PIDFILE")" //F >/dev/null 2>&1 || true
    rm -f "$PIDFILE"
  fi
  # Belt and braces: this exe name is used only by this harness.
  taskkill //IM "$(basename "$EXE")" //F >/dev/null 2>&1 || true
  if [[ -f "$SINK_PIDFILE" ]]; then
    taskkill //PID "$(cat "$SINK_PIDFILE")" //F >/dev/null 2>&1 || true
    rm -f "$SINK_PIDFILE"
  fi
}

if [[ "$MODE" == stop ]]; then
  stop_server
  echo stopped
  exit 0
fi

if ! "$PGBIN/pg_ctl.exe" -D "$PG_TOOLS/pgdata" status >/dev/null 2>&1; then
  echo "starting PostgreSQL on 5433"
  "$PGBIN/pg_ctl.exe" -D "$PG_TOOLS/pgdata" -l "$PG_TOOLS/pg.log" -o "-p 5433" -w start >/dev/null
fi
if [[ "$MODE" == fresh ]]; then
  stop_server  # the server holds connections to the database
  echo "dropping and recreating $DB"
  "$PGBIN/dropdb.exe" -h 127.0.0.1 -p 5433 -U sitewise --if-exists --force "$DB"
fi
if [[ "$("$PGBIN/psql.exe" -h 127.0.0.1 -p 5433 -U sitewise -d postgres -Atc "select 1 from pg_database where datname='$DB'")" != 1 ]]; then
  "$PGBIN/createdb.exe" -h 127.0.0.1 -p 5433 -U sitewise "$DB"
fi

# .env holds KEY=VALUE lines; a variable already set wins.
if [[ -n "$MAIL" ]]; then
  # Set before .env is read, so these win over anything in it.
  export SITEWISE_MAIL_SEND=1 SITEWISE_SMTP_ADDR="127.0.0.1:$SINK_PORT" SITEWISE_MAIL_FROM=tenders@harness.example.com.au
  export SITEWISE_SMTP_USER= SITEWISE_SMTP_PASSWORD=
  # Tenders are PDFs: the tender pass reads page images through the OCR
  # helper, found as tools/dev.ps1 finds it.
  if [[ -z "${SITEWISE_TESSERACT:-}" && -f "/c/Program Files/Tesseract-OCR/tesseract.exe" ]]; then
    export SITEWISE_TESSERACT='C:/Program Files/Tesseract-OCR/tesseract.exe'
  fi
  if [[ -z "${SITEWISE_TESSDATA:-}" && -f "$PG_TOOLS/tesseract/tessdata/eng.traineddata" ]]; then
    export SITEWISE_TESSDATA="$(cygpath -w "$PG_TOOLS/tesseract/tessdata")"
  fi
  bundled="${USERPROFILE:-}/.cache/codex-runtimes/codex-primary-runtime/dependencies/python/python.exe"
  if [[ -z "${SITEWISE_OCR_PYTHON:-}" && -f "$bundled" ]]; then
    export SITEWISE_OCR_PYTHON="$bundled"
  fi
  export SITEWISE_STRIPE_SECRET_KEY=sk_test_harness_offline_placeholder
  for k in SITEWISE_STRIPE_WEBHOOK_SECRET SITEWISE_STRIPE_PRICE_STARTER_MONTHLY SITEWISE_STRIPE_PRICE_STARTER_ANNUAL            SITEWISE_STRIPE_PRICE_TEAM_MONTHLY SITEWISE_STRIPE_PRICE_TEAM_ANNUAL; do
    export "$k=harness_placeholder_$k"
  done
fi
if [[ -f "$ENV_FILE" ]]; then
  while IFS='=' read -r name value; do
    name="$(echo "$name" | tr -d '[:space:]')"
    [[ -z "$name" || "$name" == \#* ]] && continue
    value="${value%$'\r'}"; value="${value#\"}"; value="${value%\"}"; value="${value#\'}"; value="${value%\'}"
    [[ -z "${!name:-}" ]] && export "$name=$value"
  done < "$ENV_FILE"
fi
export SITEWISE_JEV_API_KEY="${SITEWISE_JEV_API_KEY:-${TYPESAFE_API_KEY:-}}"
[[ -n "$SITEWISE_JEV_API_KEY" ]] || { echo "no Jev key in .env"; exit 1; }

cd "$ROOT"
export PATH="$TOOLS/go/bin:$PATH" GOCACHE="$TOOLS/go-cache" GOPATH="$TOOLS/go-path" GOTOOLCHAIN=local
stop_server  # never let an older build answer the health check below
go build -o "$EXE" ./cmd/sitewise

SECRET="$TOOLS/synth-session-secret"
[[ -f "$SECRET" ]] || head -c 32 /dev/urandom | base64 > "$SECRET"
export SITEWISE_DATABASE_URL="postgres://sitewise@127.0.0.1:5433/$DB?sslmode=disable"
export SITEWISE_FILE_DIR="$TOOLS/synth-files"
export SITEWISE_SESSION_SECRET="$(cat "$SECRET")"
export SITEWISE_JEV_MODEL=jev-1.13.0
export SITEWISE_ENV=development
mkdir -p "$SITEWISE_FILE_DIR"

if [[ -n "$MAIL" ]]; then
  mkdir -p "$SINK_DIR"
  python "$ROOT/testing/synthetic/harness/smtp_sink.py" --port "$SINK_PORT" --dir "$SINK_DIR" >"$TOOLS/synth-sink.log" 2>&1 &
  cat "/proc/$!/winpid" > "$SINK_PIDFILE" 2>/dev/null || echo $! > "$SINK_PIDFILE"
fi

# Same flags as tools/dev.ps1: provisional profile thresholds, dev login.
"$EXE" serve -addr "$ADDR" -dev-login -profile-provisional >"$LOG" 2>&1 &
cat "/proc/$!/winpid" > "$PIDFILE" 2>/dev/null || echo $! > "$PIDFILE"
for _ in $(seq 1 240); do
  if curl -s -m 1 "http://$ADDR/health" >/dev/null 2>&1; then
    echo "SiteWise (synthetic) on http://$ADDR, log $LOG"
    if [[ -n "$MAIL" ]]; then
      # /dev/login makes the dev organisation; then the operator's plan.
      curl -s -m 10 -o /dev/null "http://$ADDR/dev/login"
      "$EXE" set-plan -org "$DEV_ORG" -plan team
      echo "mail to the SMTP sink on 127.0.0.1:$SINK_PORT, saved in $SINK_DIR"
    fi
    exit 0
  fi
  sleep 0.25
done
echo "did not start; see $LOG"; tail -20 "$LOG"; exit 1
