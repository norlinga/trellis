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

// Exercise the saved-file review cycle without touching tracked example files.
async function checkReview(root) {
  const dir = await fs.mkdtemp(path.join(root.fsPath, "trellis-review-"));
  const source = vscode.Uri.file(path.join(dir, "tickets.go"));
  const contract = vscode.Uri.file(source.fsPath + ".trellis");
  const test = path.join(dir, "tickets_test.go");
  const original = name => path.join(root.fsPath, "examples/review", name);
  const expectStatus = async status => {
    let titles;
    await eventually("Expected a source CodeLens for " + status, async () => {
      const lenses = await vscode.commands.executeCommand("vscode.executeCodeLensProvider", source, 5);
      titles = lenses?.map(lens => lens.command?.title);
      return titles?.some(title => title?.includes("Trellis") && title.includes(status));
    }).catch(error => {
      throw new Error(error.message + ", saw " + JSON.stringify(titles));
    });
  };
  try {
    for (const name of ["tickets.go", "tickets.go.trellis", "tickets_test.go"]) {
      await fs.copyFile(original(name), path.join(dir, name));
    }
    const editor = await vscode.window.showTextDocument(source);
    await expectStatus("current");
    await editor.edit(edit => edit.insert(new vscode.Position(0, 0), "// Unsaved edit\n"));
    await expectStatus("current · unsaved edits");
    await editor.document.save();
    await expectStatus("source changed");
    await fs.copyFile(original("tickets.go"), source.fsPath);
    await expectStatus("current");
    const hasDrift = () => vscode.languages.getDiagnostics(contract).some(d => d.code === "review-drift");
    await fs.appendFile(test, "\n// Verification edit\n");
    await expectStatus("verification changed");
    await fs.unlink(test);
    await expectStatus("unavailable");
    await fs.writeFile(test, "// Restored with changes\n");
    await expectStatus("verification changed");
    await eventually("Missing drift warning on paired contract", hasDrift);
    await fs.appendFile(source.fsPath, "\n// Source edit\n");
    await expectStatus("source, verification changed");
    await fs.appendFile(contract.fsPath, "\n# Contract edit\n");
    await expectStatus("source, contract, verification changed");
    const before = await fs.readFile(contract.fsPath, "utf8");
    const evidence = await vscode.commands.executeCommand("trellis.reviewContract", source);
    assert.equal(evidence[2].fsPath, test);
    const added = await vscode.commands.executeCommand("trellis.compareEvidence", 2);
    assert.equal((await vscode.workspace.openTextDocument(added)).getText(), "");
    await vscode.commands.executeCommand("trellis.closeReview");
    assert.equal(await fs.readFile(contract.fsPath, "utf8"), before);
    for (const name of ["tickets.go", "tickets.go.trellis", "tickets_test.go"]) {
      await fs.copyFile(original(name), path.join(dir, name));
    }
    await expectStatus("current");
    await eventually("Review warning persisted after restore", () => !hasDrift());
    const lenses = await vscode.commands.executeCommand("vscode.executeCodeLensProvider", source, 5);
    const {command} = lenses.find(lens => lens.command?.title.includes("Trellis"));
    await vscode.commands.executeCommand(command.command, ...command.arguments);
    assert.equal(vscode.window.activeTextEditor.document.uri.fsPath, contract.fsPath);
  } finally {
    await fs.rm(dir, {recursive: true, force: true});
  }
}

async function run() {
  const root = vscode.workspace.workspaceFolders[0].uri;
  await checkReview(root);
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
  const implementation = await vscode.workspace.openTextDocument(source);
  const line = implementation.lineAt(implementations[0].range.start.line);
  assert.match(line.text, /^func Parse\(/, "Go to Implementation must reach the Parse declaration");
  const links = await execute("vscode.executeLinkProvider", uri);
  assert.ok(links.some(link => link.target?.path.endsWith("/internal/parser/parser_test.go")));
  for (const expected of [source, uri]) {
    await execute("trellis.switchSourceContract");
    assert.equal(vscode.window.activeTextEditor.document.uri.fsPath, expected.fsPath);
  }
  const evidence = await execute("trellis.reviewContract", uri);
  assert.deepEqual(evidence.map(file => path.basename(file.fsPath)),
    ["parser.go.trellis", "parser.go", "parser_test.go"]);
  const base = await execute("trellis.compareEvidence", 1);
  assert.equal(base.scheme, "trellis-base");
  assert.match((await vscode.workspace.openTextDocument(base)).getText(), /func Parse\(/);
  await execute("trellis.closeReview");
  await checkWorkspace(root);
  await execute("trellis.workspace.focus");
  const report = await execute("trellis.refreshWorkspace");
  assert.ok(report.edges > 0);
  assert.match(report.coverage, /sources paired/);
  assert.ok(report.groups.contracts.some(item => item.uri === uri.toString()));
  console.log("Trellis navigation, diagnostics, review indicators, sidebar and guided diffs passed");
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
