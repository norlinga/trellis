import * as vscode from "vscode";
import type { LanguageClient } from "vscode-languageclient/node";

interface Entry { path: string; uri: string; detail: string; line: number }
interface Summary { groups: Record<string, Entry[]>; coverage: string; edges: number }
const sections = [
  ["review", "Review required", "eye"],
  ["dependencies", "Dependency issues", "references"],
  ["policy", "Architecture", "organization"],
  ["coverage", "Coverage gaps", "files"],
  ["untracked", "Untracked", "circle-outline"],
  ["issues", "Other findings", "warning"],
  ["contracts", "Contracts", "book"]
] as const;

class Row extends vscode.TreeItem {
  children?: Row[];
}

function rows(report: Summary): Row[] {
  return sections.map(([key, name, icon]) => {
    const entries = report.groups[key] ?? [];
    const section = new Row(name, entries.length ? vscode.TreeItemCollapsibleState.Collapsed : vscode.TreeItemCollapsibleState.None);
    section.id = key;
    section.iconPath = new vscode.ThemeIcon(icon);
    section.description = key === "coverage" ? entries.length + " · " + report.coverage : String(entries.length);
    section.children = entries.map(entry => {
      const uri = vscode.Uri.parse(entry.uri);
      const row = new Row(entry.path.slice(entry.path.lastIndexOf("/") + 1));
      row.description = entry.detail;
      row.tooltip = entry.path + " · " + entry.detail;
      row.resourceUri = uri;
      if (entry.path.endsWith(".trellis")) row.contextValue = "contract";
      row.iconPath = vscode.ThemeIcon.File;
      const pos = new vscode.Position(entry.line - 1, 0);
      row.command = { command: "vscode.open", title: "Open", arguments: [uri, {selection: new vscode.Range(pos, pos)}] };
      return row;
    });
    return section;
  });
}

export function registerSidebar(context: vscode.ExtensionContext, client: LanguageClient): void {
  const changed = new vscode.EventEmitter<void>();
  let roots: Row[] = [];
  const view = vscode.window.createTreeView<Row>("trellis.workspace", {
    treeDataProvider: {
      onDidChangeTreeData: changed.event,
      getTreeItem: row => row,
      getChildren: row => row ? row.children : roots
    }
  });
  let active: Promise<Summary | undefined> | undefined;
  let pending = false;
  let disposed = false;
  async function load() {
    try {
      view.description = "Reading saved files…";
      const report = await client.sendRequest<Summary>("trellis/workspaceSummary");
      if (disposed) return;
      roots = rows(report);
      view.description = "Saved · " + report.edges + " dependencies";
      view.message = undefined;
      changed.fire();
      return report;
    } catch (error) {
      if (disposed) return;
      roots = [];
      view.description = undefined;
      view.message = "Could not load workspace. " + String(error);
      changed.fire();
    }
  }
  function refresh() {
    if (active) {
      pending = true;
      return active;
    }
    active = load().finally(() => {
      active = undefined;
      if (pending && !disposed && view.visible) void refresh();
      pending = false;
    });
    return active;
  }
  let timer: NodeJS.Timeout | undefined;
  function schedule() {
    clearTimeout(timer);
    if (view.visible) timer = setTimeout(() => {
      if (view.visible) void refresh();
    }, 600);
  }
  const watcher = vscode.workspace.createFileSystemWatcher("**/{*.trellis,*.trellis-policy,.trellis-coverage}");
  context.subscriptions.push(view, changed, watcher,
    vscode.commands.registerCommand("trellis.refreshWorkspace", refresh),
    view.onDidChangeVisibility(event => { if (event.visible) void refresh(); }),
    vscode.workspace.onDidSaveTextDocument(schedule),
    watcher.onDidCreate(schedule), watcher.onDidChange(schedule), watcher.onDidDelete(schedule),
    {dispose: () => { disposed = true; clearTimeout(timer); }}
  );
  if (view.visible) void refresh();
}
