import { execFile } from "node:child_process";
import { relative, sep } from "node:path";
import { promisify } from "node:util";
import * as vscode from "vscode";
import type { LanguageClient } from "vscode-languageclient/node";

const exec = promisify(execFile);
interface Snapshot {
  status: string;
  reviewID: string;
  tests: string[];
  detail?: string;
  contractChanged?: boolean;
}
interface Session {
  root: string;
  contract: vscode.Uri;
  files: vscode.Uri[];
  snapshot: Snapshot;
  base?: string;
}
const decisions = [
  { label: "Initial review", flag: "--init", description: "Record the first baseline" },
  { label: "Updated contract", flag: "--updated-contract", description: "The contract changed" },
  { label: "Unchanged contract", flag: "--unchanged-contract", description: "Only implementation or tests changed" }
];

async function git(root: string, ...args: string[]): Promise<string> {
  const { stdout } = await exec("git", ["--literal-pathspecs", ...args], {
    cwd: root, maxBuffer: 16 * 1024 * 1024, timeout: 15000
  });
  return stdout;
}

async function resolveBase(root: string, ref: string): Promise<string> {
  return (await git(root, "rev-parse", "--verify", "--end-of-options", ref + "^{commit}")).trim();
}

function assertSaved(session: Session) {
  for (const doc of vscode.workspace.textDocuments) {
    if (doc.isDirty && session.files.some(file => file.fsPath === doc.uri.fsPath)) {
      throw new Error("Save or discard edits in " + doc.fileName + " and reopen the review.");
    }
  }
}

// Reconcile enforces the same rules. Checking here keeps a mismatched choice
// from costing the reviewer a written reason.
function assertFits(flag: string, snapshot: Snapshot) {
  const untracked = snapshot.status === "untracked";
  if (untracked !== (flag === "--init")) {
    throw new Error(untracked ? "This contract has no baseline. Record an initial review."
      : "This contract already has a baseline. An initial review does not apply.");
  }
  if (!untracked && !!snapshot.contractChanged !== (flag === "--updated-contract")) {
    throw new Error(snapshot.contractChanged ? "The contract changed since the last review, so it cannot be recorded as unchanged."
      : "The contract has not changed since the last review, so it cannot be recorded as updated.");
  }
}

function row(label: string, icon: string, command: string, ...args: unknown[]): vscode.TreeItem {
  const item = new vscode.TreeItem(label);
  item.iconPath = new vscode.ThemeIcon(icon);
  item.command = {title: label, command, arguments: args};
  return item;
}

export function registerGuide(context: vscode.ExtensionContext, client: LanguageClient, executable: string): void {
  let session: Session | undefined;
  let writing = false;
  const changed = new vscode.EventEmitter<void>();
  const history = new Map<string, string>();
  const commands = vscode.commands;
  const inspect = (contract: vscode.Uri) =>
    client.sendRequest<Snapshot | null>("trellis/reviewStatus", {uri: contract.toString()});

  function rows(): vscode.TreeItem[] {
    if (!session) return [];
    const { root, files, snapshot, base } = session;
    const comparison = row("Git base", "git-commit", "trellis.chooseBase");
    comparison.description = base?.slice(0, 10) ?? "Choose revision";
    const items = [comparison];
    files.forEach((file, index) => {
      const kind = index === 0 ? "Contract" : index === 1 ? "Source" : "Test";
      const item = row(kind, base ? "diff" : "file", "trellis.compareEvidence", index);
      item.description = relative(root, file.fsPath);
      item.tooltip = (base ? "Compare " : "Open ") + item.description;
      items.push(item);
    });
    items.push(row("Reload saved evidence", "refresh", "trellis.reloadReview"));
    if (snapshot.status !== "current") items.push(row("Record decision…", "check", "trellis.recordDecision"));
    items.push(row("Close review", "close", "trellis.closeReview"));
    return items;
  }
  const view = vscode.window.createTreeView("trellis.review", {
    treeDataProvider: {onDidChangeTreeData: changed.event, getTreeItem: item => item, getChildren: rows}
  });

  async function open(input?: vscode.Uri | vscode.TreeItem, revision?: string) {
    const uri = input instanceof vscode.Uri ? input : input?.resourceUri ?? vscode.window.activeTextEditor?.document.uri;
    const root = vscode.workspace.workspaceFolders?.[0]?.uri.fsPath;
    if (!root || uri?.scheme !== "file") throw new Error("Open a local project and select a source file or contract.");
    const contract = uri.path.endsWith(".trellis") ? uri : uri.with({path: uri.path + ".trellis"});
    const snapshot = await inspect(contract);
    if (!snapshot?.reviewID) throw new Error(snapshot?.detail ?? "No reviewable contract in the first workspace folder.");
    const source = contract.with({path: contract.path.slice(0, -".trellis".length)});
    const files = [contract, source, ...snapshot.tests.map(test => vscode.Uri.parse(test))];
    const base = revision ?? await resolveBase(root, "HEAD").catch(() => undefined);
    const next = {root, contract, files, snapshot, base};
    assertSaved(next);
    session = next;
    await commands.executeCommand("setContext", "trellis.reviewActive", true);
    view.description = snapshot.status;
    view.message = relative(root, contract.fsPath) + " · " + (base ? "Select a file to compare with Git." : "No HEAD. Select a file to open it.");
    changed.fire();
    await commands.executeCommand("trellis.review.focus");
    return files;
  }

  async function compare(index: number) {
    const current = session;
    if (!current || !current.files[index]) return;
    assertSaved(current);
    const { root, files, base } = current;
    const file = files[index];
    if (!base) return vscode.window.showTextDocument(file);
    const name = relative(root, file.fsPath).split(sep).join("/");
    const entry = await git(root, "ls-tree", "-z", base, "--", name);
    const blob = /^100[0-7]{3} blob ([a-f0-9]+)\t/.exec(entry);
    if (entry && !blob) throw new Error("The Git base entry is not a regular file.");
    const content = blob ? await git(root, "cat-file", "blob", blob[1]) : "";
    const left = file.with({scheme: "trellis-base", query: base});
    history.set(left.toString(), content);
    const title = name + " · " + (blob ? base.slice(0, 10) : "New file") + " ↔ Working tree";
    await commands.executeCommand("vscode.diff", left, file, title);
    return left;
  }

  async function record() {
    const current = session;
    if (!current || writing || current.snapshot.status === "current") return;
    const {root, contract, snapshot} = current;
    writing = true;
    try {
      assertSaved(current);
      const decision = await vscode.window.showQuickPick(decisions, {
        title: relative(root, contract.fsPath) + " · " + snapshot.status,
        placeHolder: "Choose the decision supported by your review"
      });
      if (!decision) return;
      assertFits(decision.flag, snapshot);
      const reason = await vscode.window.showInputBox({
        title: decision.label, prompt: "What evidence supports this decision?",
        validateInput: text => !text.trim() || /["\r\n\0]/.test(text) ? "Enter a single line without double quotes." : undefined
      });
      if (!reason?.trim()) return;
      const confirm = await vscode.window.showWarningMessage(
        "Record " + decision.label.toLowerCase() + " for " + relative(root, contract.fsPath) + "?",
        {modal: true, detail: reason.trim() + "\n\nUpdates review metadata only. Trellis has not run your tests."}, "Record review"
      );
      if (!confirm) return;
      const latest = await inspect(contract);
      if (session !== current || latest?.reviewID !== snapshot.reviewID) {
        throw new Error("Evidence changed. Reload the review and inspect the new files.");
      }
      assertSaved(current);
      await exec(executable, ["reconcile", contract.fsPath, decision.flag,
        "--expect-review", snapshot.reviewID, "--reason", reason.trim()], {cwd: root});
      void vscode.window.showInformationMessage("Recorded review for " + relative(root, contract.fsPath));
      if (session === current) await open(contract, current.base);
      await commands.executeCommand("trellis.refreshWorkspace");
    } finally {
      writing = false;
    }
  }

  function action<T extends unknown[]>(id: string, fn: (...args: T) => Promise<unknown>) {
    return commands.registerCommand(id, async (...args: T) => {
      try { return await fn(...args); }
      catch (error) {
        void vscode.window.showErrorMessage("Trellis: " + (error instanceof Error ? error.message : String(error)));
      }
    });
  }
  context.subscriptions.push(view, changed,
    vscode.workspace.registerTextDocumentContentProvider("trellis-base", {
      provideTextDocumentContent: uri => history.get(uri.toString())
    }),
    vscode.workspace.onDidCloseTextDocument(doc => history.delete(doc.uri.toString())),
    action("trellis.reviewContract", input => open(input as vscode.Uri | vscode.TreeItem)),
    action("trellis.compareEvidence", compare),
    action("trellis.recordDecision", record),
    action("trellis.reloadReview", async () => session && open(session.contract, session.base)),
    action("trellis.chooseBase", async () => {
      const current = session;
      if (!current) return;
      const ref = await vscode.window.showInputBox({prompt: "Git revision for all comparisons", value: "HEAD"});
      if (!ref?.trim()) return;
      const base = await resolveBase(current.root, ref.trim());
      if (current === session) {
        current.base = base;
        changed.fire();
      }
    }),
    action("trellis.closeReview", async () => {
      session = undefined;
      changed.fire();
      await commands.executeCommand("setContext", "trellis.reviewActive", false);
    })
  );
}
