#!/usr/bin/env bash
set -euo pipefail

usage() {
	cat <<'EOF'
Usage: migrate-tasks-to-cards.sh [options] [dir ...]

Migrate LocalKanban data directories from the legacy "task" schema to "card":
  1. Replace top-level `subtasks:` key with `subcards:` in YAML frontmatter of `*.md` files
     (Markdown body content is never modified).
  2. Remove `.local_cache.db` (and `-wal` / `-shm`) so SQLite cache is cleanly rebuilt
     with `cards` / `cards_fts` tables on next startup.

Options:
  --dry-run     Show planned changes without modifying any files
  --keep-cache  Do not remove `.local_cache.db*` files
  -h, --help    Show this help message

Arguments:
  dir ...       Target directories (default: ./cards)

Examples:
  ./scripts/migrate-tasks-to-cards.sh --dry-run ./cards ./cards.prod
  ./scripts/migrate-tasks-to-cards.sh ./cards ./cards.prod
EOF
}

dry_run=0
keep_cache=0
dirs=()

while [[ $# -gt 0 ]]; do
	case "$1" in
		--dry-run)
			dry_run=1
			shift
			;;
		--keep-cache)
			keep_cache=1
			shift
			;;
		-h|--help)
			usage
			exit 0
			;;
		--)
			shift
			while [[ $# -gt 0 ]]; do
				dirs+=("$1")
				shift
			done
			;;
		-*)
			echo "Error: unknown option: $1" >&2
			usage >&2
			exit 1
			;;
		*)
			dirs+=("$1")
			shift
			;;
	esac
done

if [[ ${#dirs[@]} -eq 0 ]]; then
	dirs=("./cards")
fi

total_scanned=0
total_updated=0
total_skipped_conflict=0
total_cache_removed=0

migrate_markdown_file() {
	local file="$1"
	total_scanned=$((total_scanned + 1))

	# Inspect frontmatter (line 1 must be `---`, ending at the next `---`)
	local status
	status=$(awk '
		{
			line = $0
			sub(/\r$/, "", line)
		}
		NR == 1 {
			if (line != "---") {
				exit 0
			}
			in_fm = 1
			next
		}
		in_fm {
			if (line == "---") {
				in_fm = 0
				exit 0
			}
			if (line ~ /^subtasks:([ \t]|$)/) {
				has_subtasks = 1
			}
			if (line ~ /^subcards:([ \t]|$)/) {
				has_subcards = 1
			}
		}
		END {
			if (has_subtasks && has_subcards) {
				print "conflict"
			} else if (has_subtasks) {
				print "migrate"
			} else {
				print "noop"
			}
		}
	' "$file")

	case "$status" in
		noop)
			return 0
			;;
		conflict)
			echo "WARN: skipping $file (frontmatter contains both subtasks: and subcards:)" >&2
			total_skipped_conflict=$((total_skipped_conflict + 1))
			return 0
			;;
		migrate)
			if [[ $dry_run -eq 1 ]]; then
				echo "[dry-run] update frontmatter: $file"
				total_updated=$((total_updated + 1))
				return 0
			fi

			local tmp_file
			tmp_file=$(mktemp "${file}.migrate.XXXXXX")
			cp -p "$file" "$tmp_file"
			awk '
				{
					raw = $0
					line = raw
					sub(/\r$/, "", line)
				}
				NR == 1 {
					if (line == "---") {
						in_fm = 1
					}
					print raw
					next
				}
				in_fm {
					if (line == "---") {
						in_fm = 0
						print raw
						next
					}
					if (line ~ /^subtasks:([ \t]|$)/) {
						sub(/^subtasks:/, "subcards:", raw)
					}
					print raw
					next
				}
				{
					print raw
				}
			' "$file" > "$tmp_file"

			mv "$tmp_file" "$file"
			echo "updated: $file"
			total_updated=$((total_updated + 1))
			;;
	esac
}

for dir in "${dirs[@]}"; do
	if [[ ! -d "$dir" ]]; then
		echo "Error: directory not found: $dir" >&2
		exit 1
	fi

	echo "==> Processing directory: $dir"

	shopt -s nullglob
	for md_file in "$dir"/*.md; do
		if [[ -f "$md_file" ]]; then
			migrate_markdown_file "$md_file"
		fi
	done
	shopt -u nullglob

	if [[ $keep_cache -eq 0 ]]; then
		for cache_name in .local_cache.db .local_cache.db-wal .local_cache.db-shm; do
			cache_path="$dir/$cache_name"
			if [[ -f "$cache_path" ]]; then
				if [[ $dry_run -eq 1 ]]; then
					echo "[dry-run] remove cache: $cache_path"
				else
					rm -f "$cache_path"
					echo "removed cache: $cache_path"
				fi
				total_cache_removed=$((total_cache_removed + 1))
			fi
		done
	fi
done

echo ""
if [[ $dry_run -eq 1 ]]; then
	echo "Dry-run complete: scanned=${total_scanned}, would_update=${total_updated}, conflicts=${total_skipped_conflict}, would_remove_cache=${total_cache_removed}"
else
	echo "Migration complete: scanned=${total_scanned}, updated=${total_updated}, conflicts=${total_skipped_conflict}, removed_cache=${total_cache_removed}"
fi
