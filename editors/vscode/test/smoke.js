const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const vscode = require("vscode");

async function eventually(message, check) {
  for (let i = 0; i < 60; i++) {
    if (await check()) return;
    await new Promise(resolve => setTimeout(resolve, 250));
  }
  assert.fail(message);
}

// Simulate a second tool adding a provider while its consumer is open.
async function checkWorkspace(root) {
  const scratch = await fs.mkdtemp(path.join(root.fsPath, "trellis-smoke-"));
  const uri = vscode.Uri.file(path.join(scratch, "consumer.trellis"));
  const provider = path.join(scratch, "provider.trellis");
  const has = code => vscode.languages.getDiagnostics(uri).some(d => d.code === code);
  try {
    await fs.writeFile(uri.fsPath, 'Feature: Consumer\n  "Test"\n  Provides:\n    - parser.Parse\n  Consumes:\n    - Smoke.target\n');
    await vscode.window.showTextDocument(uri);
    await eventually("Expected both workspace diagnostics",
      () => has("broken-link") && has("duplicate-provides"));
    await fs.writeFile(provider, 'Feature: Provider\n  "Test"\n  Provides:\n    - Smoke.target\n');
    await eventually("Expected the new provider to clear only the broken link",
      () => !has("broken-link") && has("duplicate-provides"));
    await fs.unlink(provider);
    await eventually("Expected deleting the provider to restore the warning",
      () => has("broken-link"));
  } finally {
    await fs.rm(scratch, {recursive: true, force: true});
  }
}

async function run() {
  const root = vscode.workspace.workspaceFolders[0].uri;
  const uri = vscode.Uri.joinPath(root, "internal/parser/parser.go.trellis");
  const doc = await vscode.workspace.openTextDocument(uri);
  await vscode.window.showTextDocument(doc);
  assert.equal(doc.languageId, "trellis");
  const offset = doc.getText().indexOf("parser.Parse ");
  assert.ok(offset >= 0);
  const position = doc.positionAt(offset + 2);
  const execute = vscode.commands.executeCommand;
  await eventually("Missing consumer of parser.Parse", async () => {
    const locations = await execute("vscode.executeReferenceProvider", uri, position);
    return locations?.some(loc => loc.uri.path.endsWith("/internal/lsp/workspace.go.trellis"));
  });
  const source = vscode.Uri.joinPath(root, "internal/parser/parser.go");
  const implementations = await execute("vscode.executeImplementationProvider", uri, position);
  assert.equal(implementations[0].uri.fsPath, source.fsPath);
  const links = await execute("vscode.executeLinkProvider", uri);
  assert.ok(links.some(link => link.target?.path.endsWith("/internal/parser/parser_test.go")));
  for (const expected of [source, uri]) {
    await execute("trellis.switchSourceContract");
    assert.equal(vscode.window.activeTextEditor.document.uri.fsPath, expected.fsPath);
  }
  await checkWorkspace(root);
  console.log("Trellis navigation and diagnostics passed");
}

exports.run = async () => {
  const result = process.env.TRELLIS_TEST_RESULT;
  try {
    await run();
    if (result) await fs.writeFile(result, "passed");
  } catch (error) {
    if (result) await fs.writeFile(result, error.stack || String(error));
    throw error;
  }
};
