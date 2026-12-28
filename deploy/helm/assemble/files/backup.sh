#!/bin/sh
# Dump configured MySQL databases to a gzipped SQL file, then prune old dumps.
# Credentials come from the environment (MYSQL_USER, MYSQL_PWD) and are never printed.
set -eu

die() {
  printf '%s\n' "$1" >&2
  exit 1
}

BACKUP_DIR="${BACKUP_DIR:-/backups}"
CHART_VERSION="${CHART_VERSION:-}"
KEEP_DAYS="${KEEP_DAYS:-30}"
MYSQL_HOST="${MYSQL_HOST:-}"
MYSQL_PORT="${MYSQL_PORT:-3306}"
BACKUP_DATABASES="${BACKUP_DATABASES:-}"
MYSQL_USER="${MYSQL_USER:-}"
MYSQL_PWD="${MYSQL_PWD:-}"

[ -n "$CHART_VERSION" ] || die "CHART_VERSION is required"
[ -n "$MYSQL_HOST" ] || die "MYSQL_HOST is required"
[ -n "$BACKUP_DATABASES" ] || die "BACKUP_DATABASES is required"
[ -n "$MYSQL_USER" ] || die "MYSQL_USER is required"
[ -n "$MYSQL_PWD" ] || die "MYSQL_PWD is required"
[ -d "$BACKUP_DIR" ] || die "backup directory is missing"
[ -w "$BACKUP_DIR" ] || die "backup directory is not writable"

case "$KEEP_DAYS" in
  ''|*[!0-9]*) die "KEEP_DAYS must be a non-negative integer" ;;
esac

# Reject names that would break the dump command or the filename.
for db in $BACKUP_DATABASES; do
  case "$db" in
    *[!A-Za-z0-9_$-]*|'') die "invalid database name" ;;
  esac
done

stamp="$(date -u +%Y%m%dT%H%M%SZ)"
final="$BACKUP_DIR/before-${CHART_VERSION}-${stamp}.sql.gz"
# A retry in the same UTC second waits so it cannot overwrite the earlier file.
while [ -e "$final" ]; do
  sleep 1
  stamp="$(date -u +%Y%m%dT%H%M%SZ)"
  final="$BACKUP_DIR/before-${CHART_VERSION}-${stamp}.sql.gz"
done

partial="$BACKUP_DIR/.before-${CHART_VERSION}-${stamp}.sql.gz.partial"
raw="$BACKUP_DIR/.before-${CHART_VERSION}-${stamp}.sql.partial"

cleanup() {
  rm -f "$partial" "$raw"
}
trap cleanup EXIT

# Write uncompressed SQL first so a failed dump cannot look like a finished gzip.
# MYSQL_PWD is already in the environment; do not pass the password on the command line.
# Word-split BACKUP_DATABASES so mysqldump receives one argument per database.
# shellcheck disable=SC2086
if ! mysqldump \
  --host="$MYSQL_HOST" \
  --port="$MYSQL_PORT" \
  --user="$MYSQL_USER" \
  --single-transaction \
  --routines \
  --triggers \
  --events \
  --databases $BACKUP_DATABASES > "$raw"; then
  die "mysqldump failed"
fi

[ -s "$raw" ] || die "mysqldump produced an empty dump"

if ! gzip -c "$raw" > "$partial"; then
  die "gzip failed"
fi

gzip -t "$partial" || die "backup gzip is not valid"
mv "$partial" "$final"
rm -f "$raw"
trap - EXIT
cleanup

printf 'wrote %s\n' "$final"

# Newest files sort last when the UTC stamp is the key. Keep at least three.
now="$(date -u +%s)"
max_age=$((KEEP_DAYS * 86400))
list="$BACKUP_DIR/.backup-prune.list"
: > "$list"

for path in "$BACKUP_DIR"/before-*.sql.gz; do
  [ -e "$path" ] || continue
  base="${path##*/}"
  file_stamp="$(printf '%s\n' "$base" | sed -n 's/.*-\([0-9]\{8\}T[0-9]\{6\}Z\)\.sql\.gz$/\1/p')"
  [ -n "$file_stamp" ] || continue
  printf '%s %s\n' "$file_stamp" "$path" >> "$list"
done

# Sort oldest first. Count from the end so the newest three always stay.
sorted="$BACKUP_DIR/.backup-prune.sorted"
sort "$list" > "$sorted"
total="$(wc -l < "$sorted" | tr -d ' ')"
index=0
while IFS= read -r line; do
  [ -n "$line" ] || continue
  index=$((index + 1))
  remaining=$((total - index + 1))
  [ "$remaining" -gt 3 ] || continue
  file_stamp="${line%% *}"
  path="${line#* }"
  ymd="$(printf '%s' "$file_stamp" | cut -c1-8)"
  hms="$(printf '%s' "$file_stamp" | cut -c10-15)"
  hh="$(printf '%s' "$hms" | cut -c1-2)"
  mm="$(printf '%s' "$hms" | cut -c3-4)"
  ss="$(printf '%s' "$hms" | cut -c5-6)"
  file_epoch="$(date -u -d "${ymd} ${hh}:${mm}:${ss}" +%s)"
  age=$((now - file_epoch))
  if [ "$age" -gt "$max_age" ]; then
    rm -f "$path"
  fi
done < "$sorted"

rm -f "$list" "$sorted"
