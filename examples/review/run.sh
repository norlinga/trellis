#!/bin/sh
# Run the whole review in a separate, disposable repository.
set -eu
example=$(CDPATH='' cd "$(dirname "$0")" && pwd)
trellis="$example/../../trellis"
if [ ! -x "$trellis" ]; then
    echo 'Build ./trellis first with go build -o ./trellis ./cmd/trellis' >&2
    exit 1
fi
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
unset GIT_DIR GIT_WORK_TREE GIT_INDEX_FILE GIT_COMMON_DIR GIT_OBJECT_DIRECTORY
export GOWORK=off
git init -q
git config core.hooksPath /dev/null
go mod init example.org/tickets

echo '1. Declare the rule and link its tests before recording a baseline.'
sed '/^@source-hash:/d; /^@contract-hash:/d; /^@verification-hash:/d; /^@reconciliation:/d' \
    "$example/tickets.go.trellis" > tickets.go.trellis
cp "$example/.trellis-coverage" "$example/tickets.go" "$example/tickets_test.go" .
"$trellis" coverage --check .
go test .
"$trellis" reconcile tickets.go --init \
    --reason 'Checked both limits, zero and negative counts against TestAllowed'
git add -f .trellis-coverage tickets.go tickets_test.go tickets.go.trellis go.mod
git -c user.name=Reviewer -c user.email=reviewer@example.org -c commit.gpgsign=false \
    commit -qm 'feat: limit orders to four tickets'

echo '2. The ticket office raises the limit to five. Code and tests agree.'
sed 's/count <= 4/count <= 5/' "$example/tickets.go" > tickets.go
sed 's/{5, false},/{5, true},\
		{6, false},/' "$example/tickets_test.go" > tickets_test.go
go test .
echo 'The next check must fail because the contract still says four.'
if "$trellis" reconcile --check --require . > check.log 2>&1; then
    echo 'Expected drift but the check passed.' >&2
    exit 1
fi
cat check.log
grep -q 'source, verification changed' check.log
"$trellis" diff --base HEAD

echo '3. Update the guarantee and both boundary scenarios. Review the diff.'
sed 's/for 5 tickets/for 6 tickets/; s/4 tickets/5 tickets/g' tickets.go.trellis > updated
mv updated tickets.go.trellis
"$trellis" diff --base HEAD
"$trellis" reconcile tickets.go --updated-contract \
    --reason 'The ticket office approved five. TestAllowed accepts five and rejects six.'

echo '4. Run independent tests and the full set of CI checks.'
go test -count=1 .
"$trellis" graph build . > graph.log
cat graph.log
grep -Eq '^unresolved:[[:space:]]+0$' graph.log
"$trellis" lint .
"$trellis" coverage --check .
"$trellis" reconcile --check --require .
