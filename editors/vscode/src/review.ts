import * as vscode from "vscode";
import type { LanguageClient } from "vscode-languageclient/node";

interface Review {
  status: string;
  tests: string[];
  detail?: string;
  missing?: string;
}

interface Pair {
  source: vscode.Uri;
  sidecar: vscode.Uri;
  review?: Review;
  dirty: boolean;
  revision: number;
}

const suffix = ".trellis";
const start = new vscode.Range(0, 0, 0, 0);

function sidecarFor(uri: vscode.Uri): vscode.Uri {
  return uri.path.endsWith(suffix) ? uri : uri.with({ path: uri.path + suffix });
}

function title(pair: Pair): string {
  return `Trellis (saved) · ${pair.review?.status}${pair.dirty ? " · unsaved edits" : ""}`;
}

function needsReview(review: Review): boolean {
  return review.status !== "current" && review.status !== "untracked";
}

// Keep one record per open pair. Explorer and lens providers only read the
// cache, so rendering unrelated files never triggers filesystem or RPC work.
export function registerReview(context: vscode.ExtensionContext, client: LanguageClient): void {
  const pairs = new Map<string, Pair>();
  const diagnostics = vscode.languages.createDiagnosticCollection("trellis-review");
  const lenses = new vscode.EventEmitter<void>();
  const decorations = new vscode.EventEmitter<vscode.Uri[]>();
  const bar = vscode.window.createStatusBarItem(vscode.StatusBarAlignment.Left, 10);
  bar.command = "trellis.switchSourceContract";

  function updateBar(): void {
    const uri = vscode.window.activeTextEditor?.document.uri;
    const pair = uri && pairs.get(sidecarFor(uri).toString());
    if (!pair?.review) return bar.hide();
    bar.text = title(pair);
    bar.tooltip = pair.review.detail || "Switch between source and contract";
    bar.show();
  }

  function render(pair: Pair): void {
    const review = pair.review;
    if (review && needsReview(review)) {
      const unavailable = review.status === "unavailable";
      const diagnostic = new vscode.Diagnostic(
        start, review.detail ? `${title(pair)}. ${review.detail}` : title(pair),
        vscode.DiagnosticSeverity.Warning
      );
      diagnostic.source = "Trellis";
      diagnostic.code = unavailable ? "review-unavailable" : "review-drift";
      diagnostics.set(pair.sidecar, [diagnostic]);
    } else {
      diagnostics.delete(pair.sidecar);
    }
    updateBar();
    lenses.fire();
    decorations.fire([pair.source, pair.sidecar]);
  }

  function dependsOn(pair: Pair, uri: vscode.Uri): boolean {
    return pair.sidecar.toString() === uri.toString() ||
      pair.source.toString() === uri.toString() ||
      !!pair.review?.tests.some(test => vscode.Uri.parse(test).toString() === uri.toString());
  }

  function isDirty(pair: Pair): boolean {
    return vscode.workspace.textDocuments.some(doc => doc.isDirty && dependsOn(pair, doc.uri));
  }

  async function refresh(pair: Pair): Promise<void> {
    const revision = ++pair.revision;
    const uri = pair.sidecar.toString();
    let review: Review | null;
    try {
      review = await client.sendRequest<Review | null>("trellis/reviewStatus", { uri });
    } catch (error) {
      console.warn("Trellis review lookup failed", error);
      review = null;
    }
    if (pairs.get(uri) !== pair || pair.revision !== revision) return;
    if (!review && !pair.review) return;
    if (review?.missing) review.tests.push(review.missing);
    pair.review = review ?? undefined;
    pair.dirty = isDirty(pair);
    render(pair);
  }

  function track(doc: vscode.TextDocument): void {
    if (doc.uri.scheme !== "file" || !vscode.workspace.getWorkspaceFolder(doc.uri)) return;
    const sidecar = sidecarFor(doc.uri);
    if (pairs.has(sidecar.toString())) return;
    const source = sidecar.with({ path: sidecar.path.slice(0, -suffix.length) });
    const pair = { source, sidecar, dirty: false, revision: 0 };
    pairs.set(sidecar.toString(), pair);
    void refresh(pair);
  }

  function dirtyChanged(doc: vscode.TextDocument): void {
    for (const pair of pairs.values()) {
      if (!pair.review || !dependsOn(pair, doc.uri)) continue;
      const dirty = isDirty(pair);
      if (dirty !== pair.dirty) {
        pair.dirty = dirty;
        render(pair);
      }
    }
  }

  function saved(uri: vscode.Uri, includeChildren = false): void {
    // Editors can report just the parent when a tool creates a directory
    // and immediately writes or updates several children.
    const prefix = uri.toString() + "/";
    for (const pair of pairs.values()) {
      const nested = includeChildren && (pair.sidecar.toString().startsWith(prefix) ||
        pair.review?.tests.some(test => vscode.Uri.parse(test).toString().startsWith(prefix)));
      if (nested || pair.sidecar.toString() === uri.toString() || (pair.review && dependsOn(pair, uri))) {
        void refresh(pair);
      }
    }
  }

  const watcher = vscode.workspace.createFileSystemWatcher("**/*");
  context.subscriptions.push(
    diagnostics, lenses, decorations, bar, watcher,
    watcher.onDidCreate(uri => saved(uri, true)), watcher.onDidChange(saved),
    watcher.onDidDelete(uri => saved(uri, true)),
    vscode.workspace.onDidSaveTextDocument(doc => saved(doc.uri)),
    vscode.workspace.onDidChangeTextDocument(event => dirtyChanged(event.document)),
    vscode.workspace.onDidOpenTextDocument(track),
    vscode.workspace.onDidCloseTextDocument(doc => {
      const key = sidecarFor(doc.uri).toString();
      const pair = pairs.get(key);
      if (pair && !vscode.workspace.textDocuments.some(d => sidecarFor(d.uri).toString() === key)) {
        pairs.delete(key);
        if (pair.review) {
          pair.review = undefined;
          render(pair);
        }
      }
      dirtyChanged(doc);
    }),
    vscode.window.onDidChangeActiveTextEditor(updateBar),
    vscode.languages.registerCodeLensProvider({ scheme: "file" }, {
      onDidChangeCodeLenses: lenses.event,
      provideCodeLenses(doc) {
        if (doc.uri.path.endsWith(suffix)) return [];
        const pair = pairs.get(sidecarFor(doc.uri).toString());
        if (!pair?.review) return [];
        return [new vscode.CodeLens(start, {
          title: title(pair), command: "vscode.open", arguments: [pair.sidecar]
        })];
      }
    }),
    vscode.window.registerFileDecorationProvider({
      onDidChangeFileDecorations: decorations.event,
      provideFileDecoration(uri) {
        const pair = pairs.get(sidecarFor(uri).toString());
        if (!pair?.review || !needsReview(pair.review)) return;
        return new vscode.FileDecoration("!", title(pair), new vscode.ThemeColor("list.warningForeground"));
      }
    }),
    { dispose: () => pairs.clear() }
  );
  vscode.workspace.textDocuments.forEach(track);
  // The editor may start its file watcher after the first lenses appear.
  // Recheck once across that gap, and when returning from an external tool.
  function refreshOpen(): void {
    for (const pair of pairs.values()) void refresh(pair);
  }
  const startup = setTimeout(refreshOpen, 2000);
  context.subscriptions.push(
    { dispose: () => clearTimeout(startup) },
    vscode.window.onDidChangeWindowState(state => {
      if (state.focused) refreshOpen();
    })
  );
}
