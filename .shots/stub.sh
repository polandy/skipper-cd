set -euo pipefail
dir=$(mktemp -d)
add_stub() { # file, function source, export name
  git show "HEAD:$1" | awk -v fn="$2" -v name="$3" '
    /^if \(typeof module !== .undefined. && module.exports\) \{$/ { last=NR }
    { l[NR]=$0 }
    END { for (i=1;i<=NR;i++) { if (i==last) print fn "\n"; print l[i]; if (i>last && l[i] ~ /module.exports = \{$/) print "    " name "," } }' > "$dir/f"
  git update-index --cacheinfo "100644,$(git hash-object -w "$dir/f"),$1"
}
add_stub internal/ui/static/app-helpers.js 'function setupRows() {
  return [];
}' setupRows
add_stub internal/ui/static/app-render.js 'function setupHTML() {
  return "".slice();
}' setupHTML
git add internal/ui/static/app-helpers.test.js internal/ui/static/app-render.test.js e2e/ui/tests
