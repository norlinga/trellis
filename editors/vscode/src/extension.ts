import { registerGuide } from "./guide";
import { registerSidebar, type Summary } from "./sidebar";
import { registerReview } from "./review";
import * as vscode from "vscode";
import {
  FileChangeType,
  LanguageClient,
  LanguageClientOptions,
  ServerOptions,
  TransportKind,
} from "vscode-languageclient/node";

let client: LanguageClient | undefined;

async function switchSourceContract(): Promise<void> {
  const active = vscode.window.activeTextEditor?.document.uri;
  if (active?.scheme !== "file") {
    void vscode.window.showInformationMessage("Open a local source file or Trellis contract first.");
    return;
  }

  const suffix = ".trellis";
  const path = active.path.endsWith(suffix)
    ? active.path.slice(0, -suffix.length)
    : active.path + suffix;
  const target = active.with({ path });
  try {
    const stat = await vscode.workspace.fs.stat(target);
    if (!(stat.type & vscode.FileType.File)) {
      void vscode.window.showWarningMessage(`Expected a file at ${target.fsPath}.`);
      return;
    }
    await vscode.window.showTextDocument(target);
  } catch (error) {
    if (error instanceof vscode.FileSystemError && error.code === "FileNotFound") {
      void vscode.window.showInformationMessage(`No matching file at ${target.fsPath}.`);
      return;
    }
    void vscode.window.showErrorMessage(`Could not open ${target.fsPath}. ${error}`);
  }
}

// Test hosts can observe automatic sidebar loads. Other hosts get no API.
interface TestApi { onDidLoadWorkspace: vscode.Event<Summary> }

export async function activate(context: vscode.ExtensionContext): Promise<TestApi | undefined> {
  context.subscriptions.push(
    vscode.commands.registerCommand("trellis.switchSourceContract", switchSourceContract)
  );

  const config = vscode.workspace.getConfiguration("trellis");
  const devBinary = context.extensionMode !== vscode.ExtensionMode.Production
    ? process.env.TRELLIS_DEV_BINARY : undefined;
  const executable = devBinary || config.get<string>("executable", "trellis");

  const serverOptions: ServerOptions = {
    run: { command: executable, args: ["lsp"], transport: TransportKind.stdio },
    debug: { command: executable, args: ["lsp"], transport: TransportKind.stdio },
  };

  const clientOptions: LanguageClientOptions = {
    documentSelector: [{ scheme: "file", language: "trellis" }],
    synchronize: {
      fileEvents: vscode.workspace.createFileSystemWatcher("**/*.trellis"),
    },
  };

  client = new LanguageClient(
    "trellis",
    "Trellis Language Server",
    serverOptions,
    clientOptions
  );

  // An editor can coalesce a directory and its children into one create event.
  // Discover sidecars under that new directory without rescanning the workspace.
  const folders = vscode.workspace.createFileSystemWatcher("**/*", false, true, true);
  context.subscriptions.push(folders, folders.onDidCreate(async uri => {
    if (uri.scheme !== "file" || uri.path.endsWith(".trellis")) return;
    try {
      const stat = await vscode.workspace.fs.stat(uri);
      if (stat.type !== vscode.FileType.Directory) return;
      const files = await vscode.workspace.findFiles(
        new vscode.RelativePattern(uri, "**/*.trellis")
      );
      if (files.length && client?.isRunning()) {
        await client.sendNotification("workspace/didChangeWatchedFiles", {
          changes: files.map(file => ({ uri: file.toString(), type: FileChangeType.Created }))
        });
      }
    } catch (error) {
      if (!(error instanceof vscode.FileSystemError && error.code === "FileNotFound")) {
        console.warn("Trellis could not inspect a new directory", error);
      }
    }
  }));

  await client.start();
  registerReview(context, client);
  const onDidLoadWorkspace = registerSidebar(context, client);
  registerGuide(context, client, executable);
  return context.extensionMode === vscode.ExtensionMode.Test ? { onDidLoadWorkspace } : undefined;
}

export function deactivate(): Thenable<void> | undefined {
  if (!client) {
    return undefined;
  }
  return client.stop();
}
