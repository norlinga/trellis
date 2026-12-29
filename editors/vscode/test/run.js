// Some editor CLIs return as soon as the window opens. Wait for the test itself.
const {spawn} = require("node:child_process");
const fs = require("node:fs/promises");
const path = require("node:path");
const {setTimeout: delay} = require("node:timers/promises");

async function main() {
  const root = process.cwd();
  const profile = path.join(root, "dist", ".editor-tests", path.basename(process.argv[2]) + "-test");
  await fs.mkdir(profile, {recursive: true});
  const result = path.join(profile, "result-" + process.pid);
  const child = spawn(process.argv[2], [
    "--disable-extensions", "--user-data-dir=" + profile,
    "--extensionDevelopmentPath=" + path.dirname(__dirname),
    "--extensionTestsPath=" + path.join(__dirname, "smoke.js"), root
  ], {
    stdio: "inherit",
    env: {...process.env, TRELLIS_DEV_BINARY: path.join(root, "trellis"), TRELLIS_TEST_RESULT: result}
  });
  child.on("error", error => { throw error; });
  for (let i = 0; i < 480; i++) {
    await delay(250);
    const status = await fs.readFile(result, "utf8").catch(error => {
      if (error.code !== "ENOENT") throw error;
    });
    if (status) {
      await fs.unlink(result);
      if (status !== "passed") throw new Error(status);
      console.log("Trellis navigation, diagnostics, review indicators, sidebar and guided reviews passed");
      return;
    }
    if (child.exitCode) throw new Error("Editor exited with " + child.exitCode);
  }
  throw new Error("No editor test result after 120 seconds");
}

main().catch(error => {
  console.error(error);
  process.exitCode = 1;
});
