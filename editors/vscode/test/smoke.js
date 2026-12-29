const assert = require("node:assert/strict");
const vscode = require("vscode");

// Run in the Extension Development Host against this checkout.
exports.run = async () => {
  const root = vscode.workspace.workspaceFolders[0].uri;
  const uri = vscode.Uri.joinPath(root, "internal/parser/parser.go.trellis");
  const doc = await vscode.workspace.openTextDocument(uri);
  await vscode.window.showTextDocument(doc);
  assert.equal(doc.languageId, "trellis");
  const offset = doc.getText().indexOf("parser.Parse ");
  assert.ok(offset >= 0);
  const position = doc.positionAt(offset + 2);
  // LanguageClient.start is asynchronous. Wait for registration and indexing.
  for (let i = 0; i < 60; i++) {
    const locations = await vscode.commands.executeCommand(
      "vscode.executeReferenceProvider", uri, position
    );
    if (locations?.some(loc => loc.uri.path.endsWith("/internal/lsp/workspace.go.trellis"))) {
      console.log("Trellis Find References passed");
      return;
    }
    await new Promise(resolve => setTimeout(resolve, 250));
  }
  assert.fail("Expected parser.Parse to be consumed by the LSP workspace");
};
