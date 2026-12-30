"use strict";

// Shared zero-dependency reader for modular web/js/*.js and web/css/*.css
// sources. Reads AppJSFiles / AppCSSFiles directly from web/bundle.go so the
// Go runtime, scripts/demo.sh, and Node test helpers share one source of truth.
const fs = require("fs");
const path = require("path");

const APP_JS_HEADER =
  "/* Collie — web console + super-agent for herdr. No build step, no framework. */\n(() => {\n  \"use strict\";\n";
const APP_JS_FOOTER = "})();\n";
const APP_PANELS_JS_HEADER =
  "/* Collie — lazy automation/peers/memory/settings panels. No build step, no framework. */\nwindow.__collieRegisterPanels = function(__H) {\n  \"use strict\";\n";
const APP_PANELS_JS_FOOTER = "  return __panelsExport;\n};\n";
const APP_WORKER_JS_HEADER =
  "/* Collie — lazy worker live task drawer. No build step, no framework. */\nwindow.__collieRegisterWorker = function(__H) {\n  \"use strict\";\n";
const APP_WORKER_JS_FOOTER = "  return __workerExport;\n};\n";
const APP_VIEWER_JS_HEADER =
  "/* Collie — lazy file viewer & image lightbox. No build step, no framework. */\nwindow.__collieRegisterViewer = function(__H) {\n  \"use strict\";\n";
const APP_VIEWER_JS_FOOTER = "  return __viewerExport;\n};\n";
const SHARE_CARD_JS_HEADER =
  "/* Collie — Chat Message Share Card Studio (Standalone zero-dependency module)\n" +
  "   Pure frontend Canvas 2D v3 Thick-Bezel Liquid Glass HD renderer with true pixel redaction,\n" +
  "   harmonious 6-coat × light/dark optical palettes (13px dark / 9px melted-seam light bezel),\n" +
  "   760px/920px dual width, syntax highlighting, per-export light/dark toggle, de-shelled footer\n" +
  "   with 40px notched Collie emblem + glass-bezel ISO 18004 QR, and Safari-safe ClipboardItem.\n" +
  "   Bridged with app.js via window.__collieShareCard. */\n" +
  "(() => {\n" +
  "  \"use strict\";\n";
const SHARE_CARD_JS_FOOTER = "})();\n";

function readBundleManifest(rootDir, varName) {
  const bundlePath = path.join(rootDir, "web", "bundle.go");
  const src = fs.readFileSync(bundlePath, "utf8");
  const re = new RegExp(`^var\\s+${varName}\\s*=\\s*\\[\\]string\\{([\\s\\S]*?)\\n\\}`, "m");
  const match = src.match(re);
  if (!match) {
    throw new Error(`web-bundle.cjs: failed to parse ${varName} from ${bundlePath}`);
  }
  const files = [];
  for (const rawLine of match[1].split("\n")) {
    const line = rawLine.replace(/\/\/.*$/, "");
    const m = line.match(/"([^"]+)"/);
    if (m) files.push(m[1]);
  }
  if (files.length === 0) {
    throw new Error(`web-bundle.cjs: empty ${varName} in ${bundlePath}`);
  }
  return files;
}

function readWebAppJS(rootDir = ".") {
  const parts = readBundleManifest(rootDir, "AppJSFiles").map((rel) =>
    fs.readFileSync(path.join(rootDir, "web", rel), "utf8")
  );
  return APP_JS_HEADER + parts.join("") + APP_JS_FOOTER;
}

function readWebAppPanelsJS(rootDir = ".") {
  const parts = readBundleManifest(rootDir, "AppPanelsJSFiles").map((rel) =>
    fs.readFileSync(path.join(rootDir, "web", rel), "utf8")
  );
  return APP_PANELS_JS_HEADER + parts.join("") + APP_PANELS_JS_FOOTER;
}

function readWebAppWorkerJS(rootDir = ".") {
  const parts = readBundleManifest(rootDir, "AppWorkerJSFiles").map((rel) =>
    fs.readFileSync(path.join(rootDir, "web", rel), "utf8")
  );
  return APP_WORKER_JS_HEADER + parts.join("") + APP_WORKER_JS_FOOTER;
}

function readWebAppViewerJS(rootDir = ".") {
  const parts = readBundleManifest(rootDir, "AppViewerJSFiles").map((rel) =>
    fs.readFileSync(path.join(rootDir, "web", rel), "utf8")
  );
  return APP_VIEWER_JS_HEADER + parts.join("") + APP_VIEWER_JS_FOOTER;
}

function readWebShareCardJS(rootDir = ".") {
  const parts = readBundleManifest(rootDir, "ShareCardJSFiles").map((rel) =>
    fs.readFileSync(path.join(rootDir, "web", rel), "utf8")
  );
  return SHARE_CARD_JS_HEADER + parts.join("") + SHARE_CARD_JS_FOOTER;
}

function readWebAllAppJS(rootDir = ".") {
  return (
    readWebAppJS(rootDir) +
    "\n" +
    readWebAppPanelsJS(rootDir) +
    "\n" +
    readWebAppWorkerJS(rootDir) +
    "\n" +
    readWebAppViewerJS(rootDir)
  );
}

function readDemoAllAppJS(rootDir = ".") {
  return (
    fs.readFileSync(path.join(rootDir, "docs", "demo", "app.js"), "utf8") +
    "\n" +
    fs.readFileSync(path.join(rootDir, "docs", "demo", "app-panels.js"), "utf8") +
    "\n" +
    fs.readFileSync(path.join(rootDir, "docs", "demo", "app-worker.js"), "utf8") +
    "\n" +
    fs.readFileSync(path.join(rootDir, "docs", "demo", "app-viewer.js"), "utf8")
  );
}

function readWebAppCSS(rootDir = ".") {
  return readBundleManifest(rootDir, "AppCSSFiles")
    .map((rel) => fs.readFileSync(path.join(rootDir, "web", rel), "utf8"))
    .join("");
}

function readWebAsset(filePath) {
  const norm = String(filePath).replace(/\\/g, "/");
  if (norm === "web/app.js" || norm.endsWith("/web/app.js")) {
    return readWebAppJS(path.resolve(path.dirname(filePath), ".."));
  }
  if (norm === "web/app-panels.js" || norm.endsWith("/web/app-panels.js")) {
    return readWebAppPanelsJS(path.resolve(path.dirname(filePath), ".."));
  }
  if (norm === "web/app-worker.js" || norm.endsWith("/web/app-worker.js")) {
    return readWebAppWorkerJS(path.resolve(path.dirname(filePath), ".."));
  }
  if (norm === "web/app-viewer.js" || norm.endsWith("/web/app-viewer.js")) {
    return readWebAppViewerJS(path.resolve(path.dirname(filePath), ".."));
  }
  if (norm === "web/share-card.js" || norm.endsWith("/web/share-card.js")) {
    return readWebShareCardJS(path.resolve(path.dirname(filePath), ".."));
  }
  if (norm === "web/app.css" || norm.endsWith("/web/app.css")) {
    return readWebAppCSS(path.resolve(path.dirname(filePath), ".."));
  }
  return fs.readFileSync(filePath, "utf8");
}

module.exports = {
  APP_JS_HEADER,
  APP_JS_FOOTER,
  APP_PANELS_JS_HEADER,
  APP_PANELS_JS_FOOTER,
  APP_WORKER_JS_HEADER,
  APP_WORKER_JS_FOOTER,
  APP_VIEWER_JS_HEADER,
  APP_VIEWER_JS_FOOTER,
  SHARE_CARD_JS_HEADER,
  SHARE_CARD_JS_FOOTER,
  readBundleManifest,
  readWebAppJS,
  readWebAppPanelsJS,
  readWebAppWorkerJS,
  readWebAppViewerJS,
  readWebShareCardJS,
  readWebAllAppJS,
  readDemoAllAppJS,
  readWebAppCSS,
  readWebAsset,
};
