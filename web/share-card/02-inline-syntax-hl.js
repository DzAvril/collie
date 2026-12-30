  /* ──────────────────────────────────────────────────────────────────────────
     3. Auto-Sanitization & Markdown Block / Inline AST Parser
     ────────────────────────────────────────────────────────────────────────── */
  const SENSITIVE_PATTERNS = [
    // API keys, bearer tokens, secret assignments
    /\bBearer\s+[A-Za-z0-9._~+/=-]{8,}/g,
    /\b(?:sk-[A-Za-z0-9_-]{8,}|gh[pousr]_[A-Za-z0-9]{10,}|xox[baprs]-[A-Za-z0-9-]{8,}|AKIA[0-9A-Z]{12,})\b/g,
    /\b(?:api[_-]?key|access[_-]?token|auth[_-]?token|secret[_-]?key|client[_-]?secret|password|passwd)\s*[:=]\s*[^\s,;'"`]+/gi,
    // Private & loopback IPs (with optional port)
    /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|127\.0\.0\.1)(?::\d{1,5})?\b/g,
    // Email addresses
    /\b[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}\b/g,
    // File paths (Unix home/abs/relative repo paths & Windows drive paths)
    /(?:~\/|\/(?:Users|home|data\d*|var|etc|opt|srv|tmp|mnt)\/|\.\.?\/|(?:src|pkg|internal|cmd|web|app|lib|config|migration|scripts)\/)[\w@./:+~-]+/g,
    /[A-Za-z]:\\(?:[^\s\\'"`<>|]+\\)+[^\s\\'"`<>|]*/g,
    // Schema.table, git branch prefixes, env var assignments
    /\bpublic\.[a-zA-Z_][\w]*/g,
    /\b(?:feat|fix|chore|hotfix|release)\/[A-Za-z0-9._/-]+/g,
    /\b[A-Z][A-Z0-9_]{3,}=[^\s,;'"`]+/g,
  ];

  function splitSensitiveSegments(text, sanitize) {
    const s = String(text ?? "");
    if (!sanitize || !s) return [{ kind: "text", text: s }];
    const ranges = [];
    for (const re of SENSITIVE_PATTERNS) {
      re.lastIndex = 0;
      let m;
      while ((m = re.exec(s)) !== null) {
        if (!m[0]) break;
        ranges.push([m.index, m.index + m[0].length]);
      }
    }
    if (!ranges.length) return [{ kind: "text", text: s }];
    ranges.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
    const merged = [];
    for (const r of ranges) {
      if (!merged.length || r[0] > merged[merged.length - 1][1]) {
        merged.push([r[0], r[1]]);
      } else if (r[1] > merged[merged.length - 1][1]) {
        merged[merged.length - 1][1] = r[1];
      }
    }
    const out = [];
    let pos = 0;
    for (const [start, end] of merged) {
      if (start > pos) out.push({ kind: "text", text: s.slice(pos, start) });
      out.push({ kind: "masked", text: "•••" });
      pos = end;
    }
    if (pos < s.length) out.push({ kind: "text", text: s.slice(pos) });
    return out;
  }

  function isSensitiveInlineCode(code) {
    const c = String(code || "");
    if (!c) return false;
    for (const re of SENSITIVE_PATTERNS) {
      re.lastIndex = 0;
      if (re.test(c)) return true;
    }
    return /(?:^|\/)[A-Za-z0-9._-]+\.[a-z0-9]{1,5}:\d+$/i.test(c) || /^(?:GET|POST|PUT|PATCH|DELETE)\s+\/\S+/.test(c);
  }

  function tokenizeInline(raw, sanitize = false, baseStyle = null, depth = 0) {
    const s = String(raw ?? "").replace(/<br\s*\/?>/gi, "\n");
    if (!s) return [];
    const style = baseStyle || { bold: false, italic: false, strike: false, link: false };
    const tokens = [];
    const makeTextKind = (st) => (st.bold ? "bold" : (st.italic ? "italic" : "text"));
    const applyStyleFlags = (tok, st) => {
      if (st.bold) tok.bold = true;
      if (st.italic) tok.italic = true;
      if (st.strike) tok.strike = true;
      if (st.link) tok.link = true;
      return tok;
    };
    const pushPlain = (str, st = style) => {
      if (!str) return;
      const kind = makeTextKind(st);
      if (!sanitize) {
        tokens.push(applyStyleFlags({ kind, text: str }, st));
        return;
      }
      for (const seg of splitSensitiveSegments(str, true)) {
        if (seg.kind === "masked") tokens.push({ kind: "masked", text: "•••" });
        else if (seg.text) tokens.push(applyStyleFlags({ kind, text: seg.text }, st));
      }
    };
    const pushCode = (code, st = style) => {
      if (sanitize && isSensitiveInlineCode(code)) {
        tokens.push({ kind: "masked", text: "•••" });
      } else {
        tokens.push(applyStyleFlags({ kind: "code", text: code }, st));
      }
    };
    const pushNested = (inner, nextStyle) => {
      if (!inner) return;
      if (depth >= 3) {
        pushPlain(inner, nextStyle);
        return;
      }
      for (const tok of tokenizeInline(inner, sanitize, nextStyle, depth + 1)) {
        tokens.push(tok);
      }
    };
    // Match: `code` | <kbd>key</kbd> | [image:path] | ![alt](target) | [label](target) | ***bold+italic*** | **`code`** | **bold** | __bold__ | *italic* | ~~strike~~
    const re = /`([^`\n]+)`|<kbd>([^<\n]+)<\/kbd>|\[image:([^\]]+)\]|!\[([^\]\n]*)\]\(((?:[^()\s]|\([^()\s]*\))+)\)|\[([^\]\n]+)\]\(((?:[^()\s]|\([^()\s]*\))+)\)|\*\*\*([^*\n]+)\*\*\*|\*\*`([^`\n]+)`\*\*|\*\*((?:(?!\*\*).)+?)\*\*|__([^_\n]+)__|(?<![\w*])\*([^*\n]+)\*(?![\w*])|~~([^~\n]+)~~/gi;
    let last = 0;
    let m;
    while ((m = re.exec(s)) !== null) {
      if (m.index > last) pushPlain(s.slice(last, m.index), style);
      if (m[1] !== undefined) {
        pushCode(m[1], style);
      } else if (m[2] !== undefined) {
        pushCode(m[2].trim(), style);
      } else if (m[3] !== undefined) {
        const base = String(m[3]).split("/").pop() || tr("share.imageLabel", "图片");
        tokens.push({ kind: "code", text: tr("share.imageChip", "图片 · {name}", { name: sanitize ? "•••" : base }) });
      } else if (m[4] !== undefined) {
        const alt = String(m[4] || "").trim();
        const fileBase = String(m[5] || "").split(/[?#]/)[0].split("/").pop() || tr("share.imageLabel", "图片");
        const label = alt || fileBase;
        tokens.push({ kind: "code", text: tr("share.imageChip", "图片 · {name}", { name: sanitize ? "•••" : label }) });
      } else if (m[6] !== undefined) {
        pushNested(m[6], { ...style, link: true });
      } else if (m[8] !== undefined) {
        pushNested(m[8], { ...style, bold: true, italic: true });
      } else if (m[9] !== undefined) {
        pushCode(m[9], { ...style, bold: true });
      } else if (m[10] !== undefined || m[11] !== undefined) {
        let inner = m[10] ?? m[11];
        if (m[10] !== undefined && s[re.lastIndex] === "*" && (inner.split("*").length - 1) % 2 === 1) {
          inner += "*";
          re.lastIndex++;
        }
        pushNested(inner, { ...style, bold: true });
      } else if (m[12] !== undefined) {
        pushNested(m[12], { ...style, italic: true });
      } else if (m[13] !== undefined) {
        pushNested(m[13], { ...style, strike: true });
      }
      last = re.lastIndex;
    }
    if (last < s.length) pushPlain(s.slice(last), style);
    return tokens;
  }

  function plainInlineText(raw, sanitize = false) {
    return tokenizeInline(raw, sanitize).map((tok) => (tok.kind === "masked" ? "[•••]" : tok.text)).join("");
  }

  function renderInlineHtml(raw, sanitize = false) {
    return tokenizeInline(raw, sanitize).map((tok) => {
      if (tok.kind === "masked") return `<span class="sc-sens-mask" aria-label="masked">•••</span>`;
      let out = tok.kind === "code"
        ? `<code class="sc-inline-code">${esc(tok.text)}</code>`
        : esc(tok.text);
      if (tok.link) out = `<span class="sc-link">${out}</span>`;
      if (tok.strike) out = `<del>${out}</del>`;
      if (tok.italic || tok.kind === "italic") out = `<em>${out}</em>`;
      if (tok.bold || tok.kind === "bold") out = `<strong>${out}</strong>`;
      return out;
    }).join("");
  }

  function calloutLabel(kind) {
    const k = String(kind || "NOTE").toUpperCase();
    const fallbacks = { NOTE: "说明", TIP: "提示", IMPORTANT: "重要", WARNING: "注意", CAUTION: "风险" };
    return tr(`md.callout.${k}`, fallbacks[k] || "说明");
  }

  /* ──────────────────────────────────────────────────────────────────────────
     3a. Lightweight Syntax Highlighter (aligned with Collie --hl-* palette)
     ────────────────────────────────────────────────────────────────────────── */
  const CODE_LANG_MAP = {
    go: "go", golang: "go", gomod: "go",
    py: "py", python: "py", python3: "py",
    js: "js", javascript: "js", mjs: "js", cjs: "js", node: "js",
    ts: "ts", typescript: "ts", jsx: "jsx", tsx: "tsx",
    sql: "sql", mysql: "sql", postgres: "sql", postgresql: "sql", sqlite: "sql", hive: "sql", sparksql: "sql",
    json: "json", jsonc: "json", json5: "json",
    yaml: "yaml", yml: "yaml",
    sh: "sh", bash: "sh", zsh: "sh", shell: "sh", console: "sh", env: "sh",
    html: "html", htm: "html", xml: "xml", svg: "xml",
    css: "css", scss: "css", less: "css",
    diff: "diff", patch: "diff",
    rs: "rust", rust: "rust",
    java: "java", kt: "java", kotlin: "java",
    c: "c", h: "c", cpp: "cpp", "c++": "cpp", cc: "cpp", hpp: "cpp", proto: "cpp",
    toml: "toml", ini: "toml",
    dockerfile: "dockerfile", docker: "dockerfile",
    makefile: "makefile", make: "makefile",
    md: "md", markdown: "md",
  };

  function detectShareCodeLang(raw) {
    const tag = String(raw || "").trim().split(/[\s{:]/)[0].toLowerCase().replace(/^language-/, "");
    return CODE_LANG_MAP[tag] || "";
  }

  const scWordSet = (s) => new Set(s.trim().split(/\s+/));
  function scWordCls(kw, ty, cn, { ci = false, pascal = true, calls = true } = {}) {
    const kS = scWordSet(kw), tS = ty ? scWordSet(ty) : null, cS = cn ? scWordSet(cn) : null;
    return (tok, src, idx) => {
      const w = ci ? tok.toLowerCase() : tok;
      if (kS.has(w)) return "k";
      if (cS?.has(w)) return "n";
      if (tS?.has(w)) return "ty";
      if (calls) {
        let j = idx + tok.length;
        while (j < src.length && (src[j] === " " || src[j] === "\t")) j++;
        if (src[j] === "(") return "fn";
      }
      if (pascal && /^[A-Z][A-Za-z0-9_]*$/.test(tok)) return "ty";
      return "";
    };
  }

  const SC_P_CL = "//[^\\n]*";
  const SC_P_CB = "\\/\\*[\\s\\S]*?(?:\\*\\/|$)";
  const SC_P_HASH = "#[^\\n]*";
  const SC_P_DQ = '"(?:\\\\[\\s\\S]|[^"\\\\\\n])*"?';
  const SC_P_SQ = "'(?:\\\\[\\s\\S]|[^'\\\\\\n])*'?";
  const SC_P_TPL = "`(?:\\\\[\\s\\S]|[^`\\\\])*`?";
  const SC_P_NUM = "-?\\b(?:0[xX][0-9a-fA-F_]+|0[bBoO][0-9_]+|\\d[\\d_]*(?:\\.[\\d_]+)?(?:[eE][+-]?\\d+)?i?)\\b";
  const SC_P_ID = "[A-Za-z_$][\\w$]*";
  const SC_GRAMMARS = {};

  function getShareCodeGrammar(id) {
    if (!id) return null;
    if (SC_GRAMMARS[id]) return SC_GRAMMARS[id];
    let rules = null;
    let flags = "gm";
    const jsWords = scWordCls(
      "as async await break case catch class const continue debugger default delete do else enum export extends finally for from function get if implements import in instanceof interface keyof let namespace new of private protected public readonly return satisfies set static super switch throw try type typeof var void while yield",
      "any bigint boolean never number object string symbol unknown Promise Map Set Array Record Partial Omit Pick Readonly",
      "true false null undefined NaN Infinity this"
    );
    switch (id) {
      case "go":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: "`[^`]*`?", cls: "s" }, { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: SC_P_ID, cls: scWordCls(
            "break case chan const continue default defer else fallthrough for func go goto if import interface map package range return select struct switch type var module require replace exclude",
            "any bool byte comparable complex64 complex128 error float32 float64 int int8 int16 int32 int64 rune string uint uint8 uint16 uint32 uint64 uintptr",
            "true false nil iota"
          ) },
        ];
        break;
      case "py":
        rules = [
          { pat: SC_P_HASH, cls: "c" },
          { pat: '(?:[fFrRbBuU]{1,2})?(?:"""[\\s\\S]*?(?:"""|$)|\'\'\'[\\s\\S]*?(?:\'\'\'|$))', cls: "s" },
          { pat: "(?:[fFrRbBuU]{1,2})?(?:" + SC_P_DQ + "|" + SC_P_SQ + ")", cls: "s" },
          { pat: "@[A-Za-z_][\\w.]*", cls: "m" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: "[A-Za-z_][\\w]*", cls: scWordCls(
            "and as assert async await break case class continue def del elif else except finally for from global if import in is lambda match nonlocal not or pass raise return try while with yield",
            "bool bytes callable dict float frozenset int list object set slice str tuple type Exception ValueError TypeError KeyError RuntimeError OSError",
            "True False None self cls"
          ) },
        ];
        break;
      case "js": case "ts": case "jsx": case "tsx":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: SC_P_TPL, cls: "s" }, { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          ...(id === "jsx" || id === "tsx" ? [{ pat: "<\\/?[A-Za-z][\\w.]*(?=\\s|\\/|\\>)", cls: "ty" }] : []),
          { pat: "@[A-Za-z_$][\\w$.]*", cls: "m" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: SC_P_ID, cls: jsWords },
        ];
        break;
      case "sql":
        rules = [
          { pat: "--[^\\n]*", cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: "'(?:''|\\\\[\\s\\S]|[^'])*'?", cls: "s" }, { pat: SC_P_DQ, cls: "pr" }, { pat: "`[^`]*`?", cls: "pr" },
          { pat: "\\$\\d+|:[A-Za-z_]\\w*", cls: "m" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: "[A-Za-z_]\\w*", cls: scWordCls(
            "select from where and or not in exists is as join left right inner outer full cross lateral on using group by order asc desc nulls first last having limit offset union all except intersect insert into values update set delete create alter drop replace truncate table view index database schema temp temporary if case when then else end with recursive distinct over partition rows range between preceding following unbounded current row primary key foreign references default unique check constraint begin commit rollback pragma explain analyze unnest concurrently",
            "int integer bigint smallint tinyint text varchar char nvarchar boolean bool date time timestamp timestamptz datetime float double real decimal numeric json jsonb blob bytea uuid serial array map struct string",
            "null true false",
            { ci: true, pascal: false, calls: true }
          ) },
        ];
        break;
      case "json":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: SC_P_DQ, cls: (tok, src, idx) => {
            let j = idx + tok.length;
            while (j < src.length && (src[j] === " " || src[j] === "\t" || src[j] === "\n" || src[j] === "\r")) j++;
            return src[j] === ":" ? "pr" : "s";
          } },
          { pat: "\\b(?:true|false|null)\\b", cls: "n" },
          { pat: "-?\\b\\d+(?:\\.\\d+)?(?:[eE][+-]?\\d+)?\\b", cls: "n" },
        ];
        break;
      case "yaml":
        rules = [
          { pat: "(?:^|[ \\t])#[^\\n]*", cls: "c", keepLead: true },
          { pat: "^[ \\t]*(?:-[ \\t]+)?[A-Za-z0-9_.\\-]+(?=\\s*:(?:\\s|$))", cls: "pr", splitPrefix: /^([ \t]*(?:-[ \t]+)?)(.*)$/ },
          { pat: SC_P_DQ, cls: "s" }, { pat: "'(?:''|[^'\\n])*'?", cls: "s" },
          { pat: "[&*][\\w-]+|![\\w/-]+", cls: "m" },
          { pat: "\\b(?:true|false|null|yes|no|on|off)\\b", cls: "n" },
          { pat: "-?\\b\\d+(?:\\.\\d+)?\\b", cls: "n" },
        ];
        break;
      case "sh":
        rules = [
          { pat: "^#![^\\n]*", cls: "m" },
          { pat: "(?:^|[ \\t;&|()])#[^\\n]*", cls: "c", keepLead: true },
          { pat: '"(?:\\\\[\\s\\S]|[^"\\\\])*"?', cls: "s" }, { pat: "'[^']*'", cls: "s" },
          { pat: "\\$(?:\\{[^}\\n]+\\}|\\([^)\\n]*\\)|[A-Za-z_]\\w*|[0-9?!@#$*_-])", cls: "m" },
          { pat: "(?:^|[ \\t])--?[A-Za-z0-9][\\w-]*", cls: "pr", keepLead: true },
          { pat: "\\b(?:if|then|else|elif|fi|for|in|do|done|while|until|case|esac|function|select|return|exit|break|continue|export|local|readonly|declare|typeset|set|unset|shift|source|trap|exec|eval)\\b", cls: "k" },
          { pat: "\\b(?:echo|printf|cd|pwd|test|read|kill|wait|true|false)\\b", cls: "fn" },
          { pat: "-?\\b\\d+\\b", cls: "n" },
        ];
        break;
      case "html": case "xml":
        rules = [
          { pat: "<!--[\\s\\S]*?(?:-->|$)", cls: "c" },
          { pat: "<![^>]*>", cls: "m" },
          { pat: "<\\/?[A-Za-z][\\w:-]*|\\/?\\>", cls: "ty" },
          { pat: '"[^"]*"|\'[^\']*\'', cls: "s" },
          { pat: "[\\w:-]+(?=\\s*=)", cls: "pr" },
          { pat: "&[A-Za-z0-9#]+;", cls: "n" },
        ];
        break;
      case "css":
        rules = [
          { pat: SC_P_CB, cls: "c" }, { pat: SC_P_CL, cls: "c" },
          { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          { pat: "@[\\w-]+", cls: "k" },
          { pat: "--[\\w-]+", cls: "m" },
          { pat: "#[0-9a-fA-F]{3,8}\\b", cls: "n" },
          { pat: "[a-zA-Z-]+(?=\\s*:)", cls: "pr" },
          { pat: "-?\\b\\d+(?:\\.\\d+)?(?:px|em|rem|dvh|svh|vh|vw|%|s|ms|deg|fr|ch)?\\b", cls: "n" },
          { pat: "\\b(?:var|calc|min|max|clamp|color-mix|light-dark|linear-gradient|radial-gradient|url|rgb|rgba|hsl|hsla)(?=\\()", cls: "fn" },
        ];
        break;
      case "diff":
        rules = [
          { pat: "^(?:diff |index |--- |\\+\\+\\+ )[^\\n]*", cls: "m" },
          { pat: "^@@[^\\n]*", cls: "fn" },
          { pat: "^\\+[^\\n]*", cls: "add" },
          { pat: "^-[^\\n]*", cls: "del" },
        ];
        break;
      case "md":
        rules = [
          { pat: "^#{1,6}\\s[^\\n]*", cls: "fn" },
          { pat: "`[^`\\n]+`", cls: "s" },
          { pat: "\\*\\*[^*\\n]+\\*\\*", cls: "k" },
          { pat: "\\[[^\\]\\n]+\\]\\([^)\\n]+\\)", cls: "ty" },
          { pat: "^>\\s[^\\n]*", cls: "c" },
        ];
        break;
      case "rust":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: "#!?\\[[^\\]\\n]*\\]", cls: "m" },
          { pat: 'r#*"[\\s\\S]*?"#*', cls: "s" }, { pat: SC_P_DQ, cls: "s" },
          { pat: "'(?:\\\\.|[^'\\\\\\n])'", cls: "s" },
          { pat: "'[a-zA-Z_]\\w*\\b", cls: "m" },
          { pat: "\\b[a-z_]\\w*!", cls: "m" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: "[A-Za-z_]\\w*", cls: scWordCls(
            "as async await break const continue crate dyn else enum extern fn for if impl in let loop match mod move mut pub ref return self Self static struct super trait type unsafe use where while",
            "bool char f32 f64 i8 i16 i32 i64 i128 isize str u8 u16 u32 u64 u128 usize String Vec Option Result Box Rc Arc Cow",
            "true false None Some Ok Err"
          ) },
        ];
        break;
      case "java":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          { pat: "@[A-Za-z_][\\w.]*", cls: "m" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: SC_P_ID, cls: scWordCls(
            "abstract assert break case catch class const continue default do else enum extends final finally for fun goto if implements import in instanceof interface internal native new object open override package private protected public record return sealed static strictfp super suspend switch synchronized throw throws transient try val var volatile when while yield",
            "boolean byte char double float int long short void String List Map Set Optional Object Integer Long Double Boolean",
            "true false null this"
          ) },
        ];
        break;
      case "c": case "cpp":
        rules = [
          { pat: SC_P_CL, cls: "c" }, { pat: SC_P_CB, cls: "c" },
          { pat: "^[ \\t]*#[ \\t]*[a-zA-Z_]\\w*[^\\n]*", cls: "m" },
          { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          { pat: SC_P_NUM, cls: "n" },
          { pat: "[A-Za-z_]\\w*", cls: scWordCls(
            "alignas alignof auto break case catch class co_await co_return co_yield constexpr consteval constinit const const_cast continue decltype default delete do dynamic_cast else enum explicit export extern final for friend goto if inline mutable namespace new noexcept operator override private protected public register reinterpret_cast requires return sizeof static static_assert static_cast struct switch template thread_local throw try typedef typeid typename union using virtual volatile while message service rpc repeated optional required",
            "bool char char8_t char16_t char32_t double float int long short signed size_t ssize_t int8_t int16_t int32_t int64_t uint8_t uint16_t uint32_t uint64_t uintptr_t ptrdiff_t void wchar_t string vector map unordered_map set unique_ptr shared_ptr bytes",
            "true false nullptr NULL this"
          ) },
        ];
        break;
      case "toml":
        rules = [
          { pat: SC_P_HASH, cls: "c" },
          { pat: "^[ \\t]*\\[\\[?[^\\]\\n]+\\]\\]?", cls: "ty" },
          { pat: '"""[\\s\\S]*?(?:"""|$)|\'\'\'[\\s\\S]*?(?:\'\'\'|$)', cls: "s" },
          { pat: SC_P_DQ, cls: "s" }, { pat: "'[^'\\n]*'?", cls: "s" },
          { pat: "^[ \\t]*[A-Za-z0-9_.-]+(?=\\s*=)", cls: "pr" },
          { pat: "\\b(?:true|false)\\b", cls: "n" },
          { pat: SC_P_NUM, cls: "n" },
        ];
        break;
      case "dockerfile":
        rules = [
          { pat: SC_P_HASH, cls: "c" },
          { pat: "^[ \\t]*(?:FROM|RUN|CMD|LABEL|EXPOSE|ENV|ADD|COPY|ENTRYPOINT|VOLUME|USER|WORKDIR|ARG|ONBUILD|STOPSIGNAL|HEALTHCHECK|SHELL|AS)\\b", cls: "k" },
          { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
          { pat: "\\$(?:\\{[^}\\n]+\\}|[A-Za-z_]\\w*)", cls: "m" },
          { pat: "(?:^|[ \\t])--[A-Za-z0-9][\\w=-]*", cls: "pr", keepLead: true },
          { pat: SC_P_NUM, cls: "n" },
        ];
        flags = "gim";
        break;
      case "makefile":
        rules = [
          { pat: SC_P_HASH, cls: "c" },
          { pat: "^[A-Za-z0-9_.\\-/]+(?=\\s*:[^=])", cls: "fn" },
          { pat: "^[ \\t]*(?:include|-include|ifeq|ifneq|ifdef|ifndef|else|endif|export|unexport|override|define|endef|\\.PHONY|\\.DEFAULT_GOAL)\\b", cls: "k" },
          { pat: "^[ \\t]*[A-Za-z_]\\w*(?=\\s*[:+?]?=)", cls: "pr" },
          { pat: "\\$(?:\\([^)\\n]+\\)|\\{[^}\\n]+\\}|[@<^?*+%|])", cls: "m" },
          { pat: SC_P_DQ, cls: "s" }, { pat: SC_P_SQ, cls: "s" },
        ];
        break;
    }
    if (!rules) return null;
    const compiled = { re: new RegExp(rules.map((r) => "(" + r.pat + ")").join("|"), flags), rules };
    SC_GRAMMARS[id] = compiled;
    return compiled;
  }

  function tokenizeCodeBlock(rawLines, lang) {
    const linesArr = Array.isArray(rawLines) ? rawLines.map((s) => String(s ?? "")) : [];
    const langId = detectShareCodeLang(lang);
    const grammar = getShareCodeGrammar(langId);
    if (!grammar || !linesArr.length) {
      return linesArr.map((txt) => (txt ? [{ text: txt, cls: "" }] : []));
    }
    const src = linesArr.join("\n");
    const spans = [];
    const pushSpan = (text, cls) => {
      if (!text) return;
      if (spans.length && spans[spans.length - 1].cls === cls) {
        spans[spans.length - 1].text += text;
      } else {
        spans.push({ text, cls });
      }
    };
    let pos = 0;
    for (const m of src.matchAll(grammar.re)) {
      if (m.index > pos) pushSpan(src.slice(pos, m.index), "");
      const tok = m[0];
      if (!tok) continue;
      let g = 0;
      while (g < grammar.rules.length && m[g + 1] === undefined) g++;
      const r = grammar.rules[g];
      if (r?.splitPrefix) {
        const pm = r.splitPrefix.exec(tok);
        if (pm) {
          pushSpan(pm[1], "");
          pushSpan(pm[2], r.cls || "");
        } else {
          pushSpan(tok, r.cls || "");
        }
      } else if (r?.keepLead && tok.length > 1 && /[ \t;&|()]/.test(tok[0])) {
        pushSpan(tok[0], "");
        pushSpan(tok.slice(1), typeof r.cls === "function" ? r.cls(tok.slice(1), src, m.index + 1) : (r.cls || ""));
      } else {
        const cls = typeof r?.cls === "function" ? r.cls(tok, src, m.index) : (r?.cls || "");
        pushSpan(tok, cls);
      }
      pos = m.index + tok.length;
    }
    if (pos < src.length) pushSpan(src.slice(pos), "");

    const perLine = [[]];
    for (const sp of spans) {
      const parts = sp.text.split("\n");
      for (let i = 0; i < parts.length; i++) {
        if (i > 0) perLine.push([]);
        if (parts[i]) perLine[perLine.length - 1].push({ text: parts[i], cls: sp.cls });
      }
    }
    while (perLine.length < linesArr.length) perLine.push([]);
    return perLine;
  }

  function sanitizeCodeTokens(rawLine, tokens, sanitize = false, maskText = "[•••]") {
    const base = Array.isArray(tokens) ? tokens : (rawLine ? [{ text: String(rawLine), cls: "" }] : []);
    if (!sanitize || !rawLine) return base;
    const segs = splitSensitiveSegments(rawLine, true);
    if (segs.length === 1 && segs[0].kind === "text") return base;
    // Build sensitive ranges in rawLine
    const raw = String(rawLine);
    const ranges = [];
    for (const re of SENSITIVE_PATTERNS) {
      re.lastIndex = 0;
      let m;
      while ((m = re.exec(raw)) !== null) {
        if (!m[0]) break;
        ranges.push([m.index, m.index + m[0].length]);
      }
    }
    if (!ranges.length) return base;
    ranges.sort((a, b) => a[0] - b[0] || b[1] - a[1]);
    const merged = [];
    for (const r of ranges) {
      if (!merged.length || r[0] > merged[merged.length - 1][1]) merged.push([r[0], r[1]]);
      else if (r[1] > merged[merged.length - 1][1]) merged[merged.length - 1][1] = r[1];
    }
    const out = [];
    const pushSeg = (text, cls) => {
      if (!text) return;
      if (cls !== "masked" && out.length && out[out.length - 1].cls === cls) {
        out[out.length - 1].text += text;
      } else {
        out.push({ text, cls });
      }
    };
    let cursor = 0;
    let ri = 0;
    let inMask = false;
    for (const tok of base) {
      const tStart = cursor;
      const tEnd = cursor + tok.text.length;
      cursor = tEnd;
      let p = tStart;
      while (p < tEnd) {
        while (ri < merged.length && merged[ri][1] <= p) {
          ri++;
          inMask = false;
        }
        if (ri >= merged.length || merged[ri][0] >= tEnd) {
          inMask = false;
          pushSeg(tok.text.slice(p - tStart), tok.cls);
          break;
        }
        if (p < merged[ri][0]) {
          inMask = false;
          const endPlain = Math.min(tEnd, merged[ri][0]);
          pushSeg(tok.text.slice(p - tStart, endPlain - tStart), tok.cls);
          p = endPlain;
        } else {
          if (!inMask) {
            pushSeg(maskText, "masked");
            inMask = true;
          }
          p = Math.min(tEnd, merged[ri][1]);
          if (p >= merged[ri][1]) {
            ri++;
            inMask = false;
          }
        }
      }
    }
    return out;
  }

  function renderCodeLineHtml(raw, sanitize = false, tokens = null) {
    const safeToks = sanitizeCodeTokens(raw, tokens || (raw ? [{ text: String(raw), cls: "" }] : []), sanitize, "•••");
    return safeToks.map((t) => {
      if (t.cls === "masked") return `<span class="sc-sens-mask" aria-label="masked">•••</span>`;
      return t.cls ? `<span class="sc-hl-${t.cls}">${esc(t.text)}</span>` : esc(t.text);
    }).join("");
  }

  function parseMetricExplicitTone(raw) {
    const t = String(raw || "").trim().toLowerCase();
    if (t === "ok" || t === "pos") return "pos";
    if (t === "warn" || t === "warning") return "warn";
    if (t === "danger" || t === "neg" || t === "error") return "neg";
    return "";
  }

  function parseMetricsBlock(raw) {
    const items = [];
    for (const rawLine of String(raw || "").split("\n")) {
      const line = rawLine.trim().replace(/^[-*•]\s+/, "");
      if (!line) continue;
      if (/^\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?$/.test(line)) continue;
      let label = "", value = "", delta = "", explicitTone = "";
      if (line.includes("|")) {
        const parts = line.replace(/^\|/, "").replace(/\|$/, "").split(/(?<!\\)\|/).map((s) => s.trim().replace(/\\\|/g, "|"));
        if (parts.length < 2) continue;
        label = parts[0];
        value = parts[1];
        let tail = parts.slice(2);
        if (parts.length >= 4) {
          const maybeTone = parseMetricExplicitTone(tail[tail.length - 1]);
          if (maybeTone) {
            explicitTone = maybeTone;
            tail = tail.slice(0, -1);
          }
        }
        delta = tail.filter(Boolean).join(" · ");
      } else {
        const cm = line.match(/^([^:：]+?)\s*[:：]\s*(.+)$/);
        if (!cm) continue;
        label = cm[1].trim();
        value = cm[2].trim();
      }
      if (!label || !value) continue;
      const d = delta.trim();
      // Do NOT mechanically paint '-' deltas red (e.g. "-34.2% bundle size" is a positive win).
      // Keep '-' neutral muted gray by default unless explicitly marked danger.
      const tone = explicitTone || (/^(?:[+↑▲↗])/.test(d) ? "pos" : "");
      items.push({ label, value, delta: d, tone });
    }
    return items.length ? items : null;
  }

  function parseStepsBlock(raw) {
    const items = [];
    for (const rawLine of String(raw || "").split("\n")) {
      const line = rawLine.trim();
      if (!line) continue;
      const m = line.match(/^(?:(?:[-*•]|\d+[.)])\s+)?\[([xX~*! ])\]\s+(.+)$/);
      if (!m) continue;
      const sig = m[1];
      const status = (sig === "x" || sig === "X") ? "done"
        : (sig === "~" || sig === "*") ? "active"
        : sig === "!" ? "error"
        : "todo";
      const rest = m[2].trim();
      const parts = rest.split(/(?<!\\)\|/).map((s) => s.trim().replace(/\\\|/g, "|"));
      const title = parts[0] || "";
      const note = parts.slice(1).filter(Boolean).join(" · ");
      if (!title) continue;
      items.push({ status, title, note });
    }
    return items.length ? items : null;
  }

  const SC_IMG_EXT_RE = /\.(?:png|jpe?g|gif|webp|bmp|avif|heic|heif|svg)(?:[?#].*)?$/i;
  const SC_UPLOAD_PATH_RE = /(?:~\/|\/(?:home|Users|var|tmp|private|data\d*)\/|[A-Za-z]:\\)[^\s"'`<>]*?\.collie[\\/]uploads[\\/][^\s"'`<>]+/gi;

  function looksLikeAttachPath(line) {
    return /^(?:\/|~\/|\.\.?\/|[A-Za-z]:\\)/.test(String(line || "").trim());
  }

  function classifyAttachPaths(paths) {
    let imageCount = 0;
    let fileCount = 0;
    const seen = new Set();
    for (const raw of paths || []) {
      const p = String(raw || "").trim().replace(/^[ \t]*[-•]\s+/, "").trim();
      if (!p) continue;
      const k = p.toLowerCase();
      if (seen.has(k)) continue;
      seen.add(k);
      if (SC_IMG_EXT_RE.test(p)) imageCount++;
      else fileCount++;
    }
    return { imageCount, fileCount, attachCount: imageCount + fileCount };
  }

  function formatUserAttachLabel(info) {
    const imgN = Number(info?.imageCount) || 0;
    const fileN = Number(info?.fileCount) || 0;
    const total = Number(info?.count ?? info?.attachCount) || (imgN + fileN);
    const parts = [];
    if (imgN > 0) {
      parts.push(imgN === 1
        ? tr("share.imageTagSingle", "[图片]")
        : tr("share.imageTagMulti", "[图片 ×{n}]", { n: imgN }));
    }
    if (fileN > 0) {
      parts.push(fileN === 1
        ? tr("share.attachTagSingle", "[附件]")
        : tr("share.attachTagMulti", "[附件 ×{n}]", { n: fileN }));
    }
    if (!parts.length && total > 0) {
      parts.push(total === 1
        ? tr("share.attachTagSingle", "[附件]")
        : tr("share.attachTagMulti", "[附件 ×{n}]", { n: total }));
    }
    return parts.join(" ");
  }

  function stripUserAttachHeader(rawText) {
    let s = String(rawText ?? "").replace(/\r\n?/g, "\n");
    const pickCut = s.indexOf("\n\n[The human picked");
    if (pickCut >= 0) s = s.slice(0, pickCut);

    let body = s;
    const paths = [];
    const leadMatch = s.match(/^(?:Attached files?|附件)[：:]\s*\n((?:[ \t]*[-•]\s+.+\n?)+)(?:\n([\s\S]*))?$/i);
    if (leadMatch) {
      for (const line of leadMatch[1].trim().split("\n")) {
        const clean = line.replace(/^[ \t]*[-•]\s+/, "").trim();
        if (clean) paths.push(clean);
      }
      body = (leadMatch[2] || "").trim();
    } else {
      const mlIdx = Math.max(
        s.lastIndexOf("附件：\n"),
        s.lastIndexOf("附件:\n"),
        s.lastIndexOf("Attached files:\n"),
        s.lastIndexOf("Attached file:\n")
      );
      if (mlIdx >= 0 && (mlIdx === 0 || s[mlIdx - 1] === "\n")) {
        const nl = s.indexOf("\n", mlIdx);
        const after = nl >= 0 ? s.slice(nl + 1) : "";
        const cand = after.split("\n").map((l) => l.replace(/^[ \t]*[-•]\s+/, "").trim()).filter(Boolean);
        if (cand.length > 0 && cand.every((line) => looksLikeAttachPath(line) && !line.startsWith("[The human picked"))) {
          body = s.slice(0, mlIdx).trimEnd();
          paths.push(...cand);
        }
      } else {
        const slMatch = s.match(/(?:^|\n)(?:Attached files?|附件)[：:][ \t]*((?:\/|~\/|\.\.?\/|[A-Za-z]:\\)[^\n]*(?:\n(?:[ \t]*[-•]\s+)?(?:\/|~\/|\.\.?\/|[A-Za-z]:\\)[^\n]*)*)\s*$/i);
        if (slMatch && slMatch[1]) {
          const cand = slMatch[1].split("\n").map((l) => l.replace(/^[ \t]*[-•]\s+/, "").trim()).filter((line) => line && looksLikeAttachPath(line));
          if (cand.length > 0) {
            body = s.slice(0, slMatch.index).trimEnd();
            paths.push(...cand);
          }
        }
      }
    }

    if (body.includes("[image:")) {
      body = body.replace(/\[image:([^\]]+)\]/gi, (_, p) => {
        const cleaned = String(p || "").trim();
        if (cleaned) paths.push(cleaned);
        return "";
      }).replace(/^\n+|\n+$/g, "");
    }

    if (SC_UPLOAD_PATH_RE.test(body)) {
      SC_UPLOAD_PATH_RE.lastIndex = 0;
      body = body.replace(SC_UPLOAD_PATH_RE, (m) => (
        SC_IMG_EXT_RE.test(m)
          ? tr("share.imageTagSingle", "[图片]")
          : tr("share.attachTagSingle", "[附件]")
      ));
    }
    SC_UPLOAD_PATH_RE.lastIndex = 0;

    const counts = classifyAttachPaths(paths);
    return {
      body: body.trim(),
      attachCount: counts.attachCount,
      imageCount: counts.imageCount,
      fileCount: counts.fileCount,
    };
  }

  function parseTableRowCells(line) {
    const trimmed = line.trim().replace(/^\|/, "").replace(/\|$/, "");
    return trimmed.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
  }

  function isTableSepLine(line) {
    return /^\s*\|?\s*:?-+:?\s*(?:\|\s*:?-+:?\s*)+\|?\s*$|^\s*\|\s*:?-+:?\s*\|\s*$/.test(line);
  }

  const SC_NUMERIC_CELL_RE = /^(?:[+-−~≈<>≤≥]?\s*\d[\d,._]*(?:\s*[-–~\/]\s*\d[\d,._]*)?\s*(?:%|‰|[KMGTP]i?B|B|[mun]?s(?:\/op)?|min|h|d|px|fps|qps|rps|tok\/s|[KMG]|x|×|\+)?(?:\s*[（(]\s*[+-−]?\d[\d,._]*%?\s*[）)])?|[-–—]|n\/a)$/i;
  const SC_CJK_TEXT_RE = /[\u3400-\u9fff]/;

  function stripTableCellMarkdown(raw) {
    return String(raw || "")
      .replace(/`([^`]*)`/g, "$1")
      .replace(/\*\*|__|~~|\*/g, "")
      .replace(/\s+/g, " ")
      .trim();
  }

  function normalizeTableAligns(aligns, rows) {
    if (!Array.isArray(aligns)) return [];
    const safeRows = Array.isArray(rows) ? rows : [];
    return aligns.map((align, ci) => {
      if (align !== "right") return align === "center" ? "center" : "left";
      let nonEmpty = 0;
      let numeric = 0;
      let prose = 0;
      for (const row of safeRows) {
        const cell = row && Array.isArray(row.cells) ? String(row.cells[ci] || "").trim() : "";
        if (!cell) continue;
        nonEmpty++;
        const plain = stripTableCellMarkdown(cell);
        if (SC_NUMERIC_CELL_RE.test(plain)) numeric++;
        else if (SC_CJK_TEXT_RE.test(plain) || /\s/.test(plain)) prose++;
      }
      if (nonEmpty > 0 && prose > 0 && numeric / nonEmpty < 0.75) return "left";
      return "right";
    });
  }

  function parseTableAligns(line, colCount) {
    const raw = parseTableRowCells(line);
    const out = [];
    for (let i = 0; i < colCount; i++) {
      const c = String(raw[i] || "").trim();
      if (c.startsWith(":") && c.endsWith(":")) out.push("center");
      else if (c.endsWith(":")) out.push("right");
      else out.push("left");
    }
    return out;
  }

