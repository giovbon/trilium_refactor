#!/usr/bin/env bash
set -Eeuo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$ROOT_DIR"

RUN_DIR="$ROOT_DIR/.run"
PID_FILE="$RUN_DIR/trilium.pid"
mkdir -p "$RUN_DIR"

GO_ADDR="${TRILIUM_GO_ADDR:-:8080}"
LEGACY_URL="${TRILIUM_GO_LEGACY_URL:-http://127.0.0.1:${TRILIUM_LEGACY_PORT:-18089}}"
BUILD_FRONTEND=false
for arg in "$@"; do
    case "$arg" in
        --build|--rebuild) BUILD_FRONTEND=true ;;
        --help|-h)
            cat <<'USAGE'
Uso: ./run.sh [--build]

  --build, --rebuild  Força o rebuild do frontend antes de iniciar.

Variáveis de ambiente opcionais:
  TRILIUM_GO_ADDR            endereço do Go (padrão :8080)
  TRILIUM_GO_LEGACY_URL      URL interna do backend legado (padrão http://127.0.0.1:18089)
  TRILIUM_GO_DATA_DIR        diretório de dados (padrão ./data)
  TRILIUM_GO_DB_PATH         caminho do SQLite (padrão $TRILIUM_GO_DATA_DIR/trilium.db)
  TRILIUM_GO_FRONTEND_DIR    diretório do build do frontend (padrão ./frontend/dist)
  TRILIUM_GO_LEGACY_AUTOSTART  true/false (padrão true)
USAGE
            exit 0
            ;;
        *) echo "[run] Argumento desconhecido: $arg" >&2; exit 2 ;;
    esac
done

extract_port_from_addr() {
    local addr="$1"
    local port=""
    if [[ "$addr" =~ :([0-9]+)$ ]]; then
        port="${BASH_REMATCH[1]}"
    elif [[ "$addr" =~ ^[0-9]+$ ]]; then
        port="$addr"
    fi
    echo "$port"
}

extract_port_from_url() {
    local url="$1"
    local port=""
    if [[ "$url" =~ ^[a-zA-Z][a-zA-Z0-9+.-]*://[^/:]+:([0-9]+) ]]; then
        port="${BASH_REMATCH[1]}"
    elif [[ "$url" =~ ^[a-zA-Z][a-zA-Z0-9+.-]*://[^/:]+/ ]]; then
        port="80"
    fi
    echo "$port"
}

GO_PORT="$(extract_port_from_addr "$GO_ADDR")"
GO_PORT="${GO_PORT:-8080}"
LEGACY_PORT="$(extract_port_from_url "$LEGACY_URL")"
LEGACY_PORT="${LEGACY_PORT:-18089}"

listener_pids() {
    local port="$1"
    if command -v lsof >/dev/null 2>&1; then
        lsof -tiTCP:"$port" -sTCP:LISTEN 2>/dev/null | sort -u || true
    elif command -v ss >/dev/null 2>&1; then
        ss -ltnp 2>/dev/null | awk -v p=":${port}" '
            index($4, p) == length($4) - length(p) + 1 {
                while (match($0, /pid=[0-9]+/)) {
                    print substr($0, RSTART + 4, RLENGTH - 4)
                    $0 = substr($0, RSTART + RLENGTH)
                }
            }' | sort -u
    elif command -v fuser >/dev/null 2>&1; then
        fuser -n tcp "$port" 2>/dev/null | tr ' ' '\n' | grep -E '^[0-9]+$' | sort -u || true
    fi
}

wait_pid_gone() {
    local pid="$1"
    local attempts="${2:-40}"
    local i=0
    while kill -0 "$pid" 2>/dev/null && [ "$i" -lt "$attempts" ]; do
        sleep 0.1
        i=$((i + 1))
    done
    ! kill -0 "$pid" 2>/dev/null
}

stop_pid() {
    local pid="$1"
    local label="$2"
    if [ -z "$pid" ] || ! kill -0 "$pid" 2>/dev/null; then
        return 0
    fi
    local cmd
    cmd="$(ps -p "$pid" -o args= 2>/dev/null || true)"
    echo "[run] Fechando processo antigo na porta de $label (pid $pid: ${cmd:-desconhecido})"
    kill -TERM "$pid" 2>/dev/null || true
    if ! wait_pid_gone "$pid" 40; then
        echo "[run] Processo $pid não encerrou com SIGTERM; enviando SIGKILL"
        kill -KILL "$pid" 2>/dev/null || true
        wait_pid_gone "$pid" 20 || true
    fi
}

close_port() {
    local port="$1"
    local label="$2"
    [ -n "$port" ] || return 0
    local pids
    pids="$(listener_pids "$port" || true)"
    if [ -z "$pids" ]; then
        return 0
    fi
    echo "[run] Liberando porta $port ($label)..."
    for pid in $pids; do
        if [ "$pid" = "$$" ] || [ "$pid" = "$PPID" ]; then
            continue
        fi
        stop_pid "$pid" "$label"
    done
    if [ -n "$(listener_pids "$port" || true)" ]; then
        echo "[run] Aviso: ainda há processo escutando na porta $port" >&2
    fi
}

# Stop the process started by a previous run, if tracked.
if [ -f "$PID_FILE" ]; then
    OLD_PID="$(cat "$PID_FILE" 2>/dev/null || true)"
    if [ -n "${OLD_PID:-}" ] && kill -0 "$OLD_PID" 2>/dev/null; then
        stop_pid "$OLD_PID" "Trilium Go (execução anterior)"
    fi
    rm -f "$PID_FILE"
fi

# Free both the public Go port and the internal legacy bridge port. This also
# cleans up an orphan legacy process left behind by a hard kill.
close_port "$GO_PORT" "Go"
close_port "$LEGACY_PORT" "legacy"

if [ "$BUILD_FRONTEND" = true ] || [ ! -f "$ROOT_DIR/frontend/dist/index.html" ]; then
    if ! command -v pnpm >/dev/null 2>&1; then
        echo "[run] pnpm não encontrado. Instale Node.js/pnpm para gerar o frontend." >&2
        exit 1
    fi
    if [ ! -d "$ROOT_DIR/node_modules" ]; then
        echo "[run] Instalando dependências Node (pnpm install)..."
        pnpm install
    fi
    echo "[run] Gerando build do frontend..."
    pnpm run frontend:build
fi

if ! command -v go >/dev/null 2>&1; then
    echo "[run] Go não encontrado no PATH." >&2
    exit 1
fi

echo "[run] Compilando backend Go..."
GO_BIN="$RUN_DIR/trilium"
(cd "$ROOT_DIR/backend" && go build -o "$GO_BIN" ./cmd/trilium)

export TRILIUM_GO_ADDR="$GO_ADDR"
export TRILIUM_GO_LEGACY_URL="$LEGACY_URL"
export TRILIUM_GO_DATA_DIR="${TRILIUM_GO_DATA_DIR:-$ROOT_DIR/data}"
export TRILIUM_GO_DB_PATH="${TRILIUM_GO_DB_PATH:-$TRILIUM_GO_DATA_DIR/trilium.db}"
export TRILIUM_GO_FRONTEND_DIR="${TRILIUM_GO_FRONTEND_DIR:-$ROOT_DIR/frontend/dist}"
export TRILIUM_GO_LEGACY_AUTOSTART="${TRILIUM_GO_LEGACY_AUTOSTART:-true}"
export TRILIUM_GO_LEGACY_ENTRYPOINT="${TRILIUM_GO_LEGACY_ENTRYPOINT:-$ROOT_DIR/legacy-backend/apps/server/src/bridge_main.ts}"
export TRILIUM_GO_LEGACY_TOKEN="${TRILIUM_GO_LEGACY_TOKEN:-trilium-go-local-bridge}"

mkdir -p "$TRILIUM_GO_DATA_DIR"

cleanup() {
    trap - EXIT INT TERM
    if [ -n "${APP_PID:-}" ] && kill -0 "$APP_PID" 2>/dev/null; then
        kill -TERM "$APP_PID" 2>/dev/null || true
        if ! wait_pid_gone "$APP_PID" 50; then
            kill -KILL "$APP_PID" 2>/dev/null || true
            wait_pid_gone "$APP_PID" 20 || true
        fi
    fi
    rm -f "$PID_FILE"
    close_port "$LEGACY_PORT" "legacy" >/dev/null 2>&1 || true
    close_port "$GO_PORT" "Go" >/dev/null 2>&1 || true
}

trap cleanup EXIT INT TERM

echo "[run] Subindo Trilium em http://localhost:${GO_PORT} (dados em ${TRILIUM_GO_DATA_DIR})"
"$GO_BIN" &
APP_PID=$!
echo "$APP_PID" > "$PID_FILE"

set +e
wait "$APP_PID"
STATUS=$?
set -e
cleanup
exit "$STATUS"
