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

// Drive the real recording flow. Only the three prompts are simulated.
async function checkRecording(root) {
  const dir = await fs.mkdtemp(path.join(root.fsPath, "trellis-record-"));
  const names = ["tickets.go", "tickets.go.trellis", "tickets_test.go"];
  const source = path.join(dir, names[0]);
  const contract = path.join(dir, names[1]);
  const saved = {};
  for (const name of ["showQuickPick", "showInputBox", "showWarningMessage", "showErrorMessage"]) {
    saved[name] = vscode.window[name];
  }
  const reset = async () => {
    for (const name of names) {
      await fs.copyFile(path.join(root.fsPath, "examples/review", name), path.join(dir, name));
    }
  };
  const record = async ({flag, reason, confirm}) => {
    const seen = {asked: false, errors: []};
    vscode.window.showQuickPick = async items => items.find(item => item.flag === flag);
    vscode.window.showInputBox = async () => { seen.asked = true; return reason; };
    vscode.window.showWarningMessage = async (_message, _options, action) => confirm?.(action);
    vscode.window.showErrorMessage = async message => { seen.errors.push(message); };
    await vscode.commands.executeCommand("trellis.reviewContract", vscode.Uri.file(contract));
    const before = await fs.readFile(contract, "utf8");
    await vscode.commands.executeCommand("trellis.recordDecision");
    const after = await fs.readFile(contract, "utf8");
    return {...seen, after, written: after !== before};
  };
  const yes = action => action;
  try {
    await reset();
    await fs.appendFile(source, "\n// Private refactor\n");
    for (const choice of [{}, {flag: "--unchanged-contract"}, {flag: "--unchanged-contract", reason: "Checked"}]) {
      const result = await record(choice);
      assert.deepEqual([result.written, result.errors], [false, []], "Cancelling must not write or fail");
    }
    for (const flag of ["--updated-contract", "--init"]) {
      const result = await record({flag, reason: "Checked", confirm: yes});
      assert.equal(result.written, false);
      assert.equal(result.errors.length, 1);
      assert.equal(result.asked, false, flag + " must be rejected before asking for a reason");
    }
    const stale = await record({flag: "--unchanged-contract", reason: "Checked", confirm: action => {
      require("node:fs").appendFileSync(source, "// Concurrent edit\n");
      return action;
    }});
    assert.equal(stale.written, false);
    assert.match(stale.errors.join(), /Evidence changed/);

    const expectRecorded = async (flag, decision) => {
      const result = await record({flag, reason: "Smoke " + flag, confirm: yes});
      assert.deepEqual(result.errors, []);
      assert.ok(result.after.includes('@reconciliation: "' + decision + ": Smoke " + flag + '"'));
      const {after, written} = await record({flag, reason: "Again", confirm: yes});
      assert.ok(!written && after === result.after, "A current pair must have no write action");
    };
    await expectRecorded("--unchanged-contract", "unchanged contract");
    await fs.appendFile(contract, "\n# New terms\n");
    await expectRecorded("--updated-contract", "updated contract");
    const text = await fs.readFile(contract, "utf8");
    await fs.writeFile(contract, text.replace(/^@(.*-hash|reconciliation):.*\n/gm, ""));
    await expectRecorded("--init", "initial review");
  } finally {
    Object.assign(vscode.window, saved);
    await vscode.commands.executeCommand("trellis.closeReview");
    await fs.rm(dir, {recursive: true, force: true});
  }
}

// Tools edit files without the editor saving them. Use a folder inside the
// coverage scope, because the summary limits review counts to that scope.
async function checkSidebar(root) {
  const {onDidLoadWorkspace} = vscode.extensions.getExtension("norlinga.trellis-vscode").exports;
  let report;
  let loads = 0;
  const listener = onDidLoadWorkspace(value => { report = value; loads++; });
  const dir = await fs.mkdtemp(path.join(root.fsPath, "internal", "trellis-sidebar-"));
  const source = path.join(dir, "tickets.go");
  const inReview = () => report?.groups.review?.some(item => item.uri === vscode.Uri.file(source + ".trellis").toString());
  const listed = () => report?.groups.contracts.some(item => item.uri === vscode.Uri.file(source + ".trellis").toString());
  try {
    for (const name of ["tickets.go", "tickets_test.go", "tickets.go.trellis"]) {
      await fs.copyFile(path.join(root.fsPath, "examples/review", name), path.join(dir, name));
    }
    await vscode.commands.executeCommand("trellis.workspace.focus");
    await eventually("Expected the new contract in the sidebar", listed);
    assert.ok(!inReview());
    // Let events from the setup settle so that only the next edit can refresh.
    await new Promise(resolve => setTimeout(resolve, 2000));
    await fs.appendFile(source, "\n// External edit\n");
    await eventually("Expected an external source edit to require review", inReview);
    await fs.copyFile(path.join(root.fsPath, "examples/review/tickets.go"), source);
    await eventually("Expected restoring the source to clear the review", () => !inReview());
    await fs.appendFile(path.join(dir, "tickets_test.go"), "\n// External edit\n");
    await eventually("Expected an external test edit to require review", inReview);
    await vscode.commands.executeCommand("workbench.action.closeSidebar");
    await new Promise(resolve => setTimeout(resolve, 2000));
    const before = loads;
    await fs.appendFile(source, "\n// Hidden edit\n");
    await new Promise(resolve => setTimeout(resolve, 3000));
    assert.equal(loads, before, "A hidden sidebar must not scan");
  } finally {
    listener.dispose();
    await fs.rm(dir, {recursive: true, force: true});
  }
}

async function run() {
  const root = vscode.workspace.workspaceFolders[0].uri;
  await checkReview(root);
  await checkRecording(root);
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
  await checkSidebar(root);
  console.log("Trellis navigation, diagnostics, review indicators, sidebar and guided reviews passed");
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
