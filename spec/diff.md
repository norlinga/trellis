# Review a change to a contract

Run `trellis diff --base main` before you accept a change. The default
base is `HEAD`. An optional directory limits both versions of the graph.
For example, `trellis diff --base HEAD~1 api` compares that directory
with the same directory one commit ago. The base is the named revision
itself. Use a merge base as the revision to isolate changes on a branch.

The command reads Git objects and the working tree. It includes staged,
unstaged and untracked sidecars, skips hidden directories and symlink
sidecars, and treats a rename as removal and addition. Changes return
status zero. Invalid revisions, malformed sidecars or read failures return
a nonzero status. An empty report means there are no reportable changes
in the selected scope.

Read each minus line as a term the base contained and each plus line as a
term in the working tree. The report groups declarations by section and
shows whole scenarios so reviewers can see changes in step order. It
ignores declaration order, standalone comments, review dates, and stored
hashes. Removed fingerprint fields are reported separately. Changes to the reconciliation note appear separately.

For each affected sidecar, the report lists direct consumers in both
graphs. A consumer can disappear from the current graph when a provider
drops a handle. Review the previous consumers too. The lists cover all
handles of the unit and depend on the completeness of the declarations.

The report also flags changes to the paired source and to test files
referenced by either version within the selected directory. Git determines
changes to tracked files. Test results and behavioral correctness require
independent checks. Use coverage to find source files without sidecars.
