#!/usr/bin/env sh
# Fail on literals in app.css that should be design tokens (docs/dev/ui-design-concept.md, "Token check").
# Blocking (S12): exits 1 on any hit the allow-list (at most 10 justified lines) does not cover.
set -eu

cd "$(dirname "$0")/.."

CSS=${UI_TOKENS_CSS:-internal/ui/static/app.css}
DOC=${UI_TOKENS_DOC:-docs/dev/ui-design-concept.md}
ALLOW=${UI_TOKENS_ALLOW:-scripts/ui-tokens.allow}
MAX_ALLOW=10
MARKER='/* == tokens end == */'
TOKEN_RE='--(fs|lh|track|sp|r|shadow|dur|ease|z)-[a-z0-9-]+'

# Blank everything up to the marker and every comment, keeping line numbers.
strip() {
	awk -v marker="$MARKER" '
		!seen { if (index($0, marker)) seen = 1; print ""; next }
		{
			line = $0
			while (1) {
				if (inc) {
					e = index(line, "*/")
					if (!e) { line = ""; break }
					line = substr(line, e + 2); inc = 0
				}
				s = index(line, "/*")
				if (!s) break
				e = index(substr(line, s + 2), "*/")
				if (e) line = substr(line, 1, s - 1) " " substr(line, s + 2 + e + 1)
				else { line = substr(line, 1, s - 1); inc = 1; break }
			}
			print line
		}' "$1"
}

# hit <id> <extended regex> <file>: print "id:line:text" per match.
hit() {
	grep -nE -- "$2" "$3" | sed "s/^\([0-9]*\):[[:space:]]*/$1:\1:/" || true
}

# scan <css>: every hit, "id:line:text".
scan() {
	s=$(mktemp)
	strip "$1" >"$s"
	hit colour '(rgba?\(|#[0-9a-fA-F]{3,8}([^0-9a-zA-Z_-]|$))' "$s"
	hit font-size 'font-size:[^;]*[0-9]px' "$s"
	hit border-radius 'border-radius:[^;]*[0-9]px' "$s"
	hit duration '(transition|animation)[a-z-]*:[^;]*[0-9.]+m?s([^a-z]|$)' "$s"
	hit z-index 'z-index:[[:space:]]*-?[0-9]' "$s"
	grep -nE 'box-shadow:' "$s" | grep -vE 'box-shadow:[[:space:]]*(var\(|none)' |
		sed 's/^\([0-9]*\):[[:space:]]*/box-shadow:\1:/' || true
	hit letter-spacing 'letter-spacing:[^;]*[0-9]px' "$s"
	hit spacing '(gap|padding|margin)[a-z-]*:([^;]*[^-[:alnum:].])?[0-9]+px' "$s"
	hit light '\.light' "$s"
	hit state-text '(^|[^-])color:[[:space:]]*var\(--(danger|rollback|accent|success|diff-add|queued)\)' "$s"
	# outline none|0 needs :focus-visible on the same or the next six lines
	awk '
		{ l[NR] = $0 }
		END {
			for (i = 1; i <= NR; i++) {
				if (l[i] !~ /outline:[ \t]*(none|0)([ ;]|$)/) continue
				ok = 0
				for (j = i; j <= i + 6 && j <= NR; j++) if (l[j] ~ /:focus-visible/) ok = 1
				if (!ok) { t = l[i]; sub(/^[ \t]+/, "", t); print "outline-none:" i ":" t }
			}
		}' "$s"
	# one prefers-reduced-motion block; every further one is a hit
	grep -nE '@media[^{]*prefers-reduced-motion' "$s" | sed '1d' |
		sed 's/^\([0-9]*\):[[:space:]]*/reduced-motion:\1:/' || true
	rm -f "$s"
}

# drift <css> <doc>: tokens in :root before the marker vs tokens named in the doc.
drift() {
	css_t=$(mktemp)
	doc_t=$(mktemp)
	awk -v marker="$MARKER" 'index($0, marker) { exit } { print }' "$1" |
		grep -oE -- "$TOKEN_RE:" | tr -d ':' | sort -u >"$css_t"
	grep -oE -- "$TOKEN_RE" "$2" | sort -u >"$doc_t"
	comm -23 "$css_t" "$doc_t" | sed 's/^/drift:0:token in :root, not in the concept: /'
	comm -13 "$css_t" "$doc_t" | sed 's/^/drift:0:token in the concept, not in :root: /'
	rm -f "$css_t" "$doc_t"
}

report() {
	all=$(mktemp)
	scan "$CSS" >"$all"
	drift "$CSS" "$DOC" >>"$all"
	if [ -f "$ALLOW" ]; then
		pats=$(mktemp)
		sed -e '/^[[:space:]]*#/d' -e 's/[[:space:]]*#.*$//' -e '/^[[:space:]]*$/d' "$ALLOW" >"$pats"
		if [ -s "$pats" ]; then
			grep -vEf "$pats" "$all" >"$all.f" || true
			mv "$all.f" "$all"
		fi
		rm -f "$pats"
	fi
	if [ -s "$all" ]; then
		cut -d: -f1 "$all" | sort | uniq -c | sort -rn | sed 's/^/  /'
		echo
		sed 's/^/  /' "$all"
	fi
	n=$(wc -l <"$all" | tr -d ' ')
	rm -f "$all"
	lines=0
	[ ! -f "$ALLOW" ] || lines=$(sed -e '/^[[:space:]]*#/d' -e '/^[[:space:]]*$/d' "$ALLOW" | wc -l | tr -d ' ')
	if [ "$lines" -gt "$MAX_ALLOW" ]; then
		echo "ui-tokens: $ALLOW has $lines lines; at most $MAX_ALLOW, each with a reason." >&2
		exit 1
	fi
	if [ "$n" -gt 0 ]; then
		echo "ui-tokens: $n hit(s). Use a token, or add a justified line to $ALLOW." >&2
		exit 1
	fi
	echo "ui-tokens: clean ($lines allow-list line(s))."
}

self_test() {
	d=$(mktemp -d)
	trap 'rm -rf "$d"' EXIT
	cat >"$d/clean.css" <<CSS
:root { --fs-md: 13px; --sp-1: 2px; }
$MARKER
.a { color: var(--text-primary); font-size: var(--fs-md); border-radius: var(--r-md); z-index: var(--z-row);
  box-shadow: var(--shadow-1); letter-spacing: var(--track-eyebrow); transition: color var(--dur-fast) var(--ease-std); }
/* a comment: #fff 13px z-index: 9 */
.b { outline: none; margin: -1px 0 var(--sp-1); }
.b:focus-visible { outline: 2px solid var(--accent); }
@media (prefers-reduced-motion: reduce) { .a { animation: none; } }
CSS
	cat >"$d/dirty.css" <<CSS
.pre { color: #fff; }
$MARKER
.a { color: #1e1e2e; }
.b { background: rgba(0, 0, 0, 0.5); }
.c { font-size: 13px; }
.d { border-radius: 6px; }
.e { transition: color 160ms ease; }
.f { z-index: 30; }
.g { box-shadow: 0 2px 4px #000; }
.h { letter-spacing: 0.5px; }
.i { outline: none; }
.j { color: var(--danger); }
:root.light { --x: 1; }
@media (prefers-reduced-motion: reduce) { .a { animation: none; } }
@media (prefers-reduced-motion: reduce) { .b { animation: none; } }
/* multi
   line #fff */
.k { font-size: var(--fs-md); }
.l { padding: 0 var(--sp-3) 7px; gap: var(--sp-2); }
CSS
	cat >"$d/dirty.expected" <<'EXP'
colour:3
colour:4
font-size:5
border-radius:6
duration:7
z-index:8
box-shadow:9
colour:9
letter-spacing:10
outline-none:11
state-text:12
light:13
reduced-motion:15
spacing:19
EXP
	cat >"$d/doc.md" <<'DOC'
`--fs-md` `--sp-1` `--sp-9`
DOC
	fail=0
	scan "$d/clean.css" >"$d/clean.out"
	if [ -s "$d/clean.out" ]; then
		echo 'self-test: the clean fixture must have no hit, got:'
		cat "$d/clean.out"
		fail=1
	fi
	scan "$d/dirty.css" | cut -d: -f1,2 | sort >"$d/dirty.got"
	sort "$d/dirty.expected" >"$d/dirty.want"
	if ! diff "$d/dirty.want" "$d/dirty.got" >"$d/dirty.diff"; then
		echo 'self-test: the dirty fixture yields the wrong hit list (< expected, > got):'
		cat "$d/dirty.diff"
		fail=1
	fi
	drift "$d/clean.css" "$d/doc.md" | cut -d: -f1,3- >"$d/drift.got"
	# the clean fixture's :root sits before the marker: --fs-md and --sp-1 are in the doc, --sp-9 is not in :root
	if [ "$(cat "$d/drift.got")" != 'drift:token in the concept, not in :root: --sp-9' ]; then
		echo 'self-test: the docs-drift check yields the wrong list:'
		cat "$d/drift.got"
		fail=1
	fi
	# blocking: a dirty stylesheet exits 1, a clean one 0
	if UI_TOKENS_CSS="$d/dirty.css" UI_TOKENS_DOC="$d/doc.md" UI_TOKENS_ALLOW=/dev/null sh "$0" >/dev/null 2>&1; then
		echo 'self-test: a stylesheet with hits must exit non-zero'
		fail=1
	fi
	printf '`--fs-md` `--sp-1`\n' >"$d/doc-ok.md"
	if ! UI_TOKENS_CSS="$d/clean.css" UI_TOKENS_DOC="$d/doc-ok.md" UI_TOKENS_ALLOW=/dev/null sh "$0" >/dev/null 2>&1; then
		echo 'self-test: a clean stylesheet must exit zero'
		fail=1
	fi
	# the allow-list is capped
	seq 1 11 | sed 's/^/^x# r/' >"$d/big.allow"
	if UI_TOKENS_CSS="$d/clean.css" UI_TOKENS_DOC="$d/doc-ok.md" UI_TOKENS_ALLOW="$d/big.allow" sh "$0" >/dev/null 2>&1; then
		echo 'self-test: an allow-list over the cap must exit non-zero'
		fail=1
	fi
	[ "$fail" = 0 ] || exit 1
	echo 'ui-tokens self-test: OK'
}

case "${1:-}" in
--self-test) self_test ;;
'') report ;;
*) echo "usage: $0 [--self-test]" >&2; exit 2 ;;
esac
