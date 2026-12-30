package web

import (
	"bytes"
)

// stripJSCommentLines removes JS line comments (standalone and trailing), safe
// block comments (preserving ASI newlines for multiline block comments and token
// separation for inline block comments), leading indentation, trailing spaces,
// blank lines, and unambiguous horizontal spaces adjacent to `, ; ( [ { ) ] }`.
// It tracks single/double-quoted strings (including backslash continuations),
// template literals with nested `${...}` expressions, and regex literals
// `/.../flags` (including character classes and regex-vs-division context) so
// literal content and URLs like http:// or https:// are never altered.
func stripJSCommentLines(src []byte) []byte {
	n := len(src)
	out := make([]byte, 0, n)

	// tmplStack tracks nested `${ ... }` brace depths inside template literals.
	// When len(tmplStack) > 0 and top == 0, we are inside template body text.
	// When top > 0, we are inside a `${ ... }` JS expression with `top` open `{`.
	var tmplStack []int
	// parenStack tracks whether each open `(` belongs to an if/while/for/with (1)
	// or switch/catch (2) header so `/` after `)` is recognized as regex (kind 1)
	// and `{` after `)` is recognized as a control-flow block (kind 1 or 2).
	var parenStack []byte
	var braceStack []bool
	type declFrame struct {
		kind         byte // 1 = const, 2 = let
		braceDepth   int
		parenDepth   int
		bracketDepth int
	}
	var activeDecls []declFrame
	var justClosedDecl byte
	bracketDepth := 0
	inBlock := false
	blockHasNewline := false
	var inStr byte // '\'' or '"' for strings (including backslash-continued lines)
	exprAllowed := true
	afterDot := false
	var lastKwParen byte
	afterCtrlBlockHead := false
	afterFuncExprHead := false
	justClosedCtrlBlock := false
	lastSemiSafeDrop := false
	canStartSemiDrop := false
	stmtStart := true
	inFuncDecl := false
	inFuncExpr := false
	afterNewKw := false
	lineStart := true
	var identBuf [16]byte

	inTemplateBody := func() bool {
		return len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] == 0
	}
	isIdentStart := func(c byte) bool {
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || c >= 0x80
	}
	isIdentPart := func(c byte) bool {
		return isIdentStart(c) || (c >= '0' && c <= '9')
	}
	declLookaheadOK := func(kind byte, pos int) (int, bool) {
		p := pos
		for p < n && (src[p] == ' ' || src[p] == '\t') {
			p++
		}
		if p >= n {
			return pos, false
		}
		nxt := src[p]
		if nxt == '{' || (kind == 1 && nxt == '[') {
			return p, true
		}
		if isIdentStart(nxt) {
			if kind == 2 {
				q := p
				for q < n && isIdentPart(src[q]) {
					q++
				}
				w := string(src[p:q])
				if w == "in" || w == "instanceof" {
					return pos, false
				}
			}
			return p, true
		}
		return pos, false
	}
	isRegexKeyword := func(word []byte) bool {
		switch string(word) {
		case "return", "typeof", "void", "delete", "in", "instanceof", "new",
			"throw", "case", "of", "yield", "await", "else", "do",
			"export", "default", "extends":
			return true
		}
		return false
	}
	condParenKind := func(word []byte) byte {
		switch string(word) {
		case "if", "while", "for", "with":
			return 1
		case "switch", "catch":
			return 2
		}
		return 0
	}
	isDirectCtrlBlockKw := func(word []byte) bool {
		switch string(word) {
		case "else", "try", "finally", "do", "catch":
			return true
		}
		return false
	}
	isJSPunct := func(c byte) bool {
		switch c {
		case ',', ';', '(', ')', '[', ']', '{', '}', ':', '?', '=', '+', '-', '*', '/', '%', '&', '|', '^', '~', '!', '<', '>':
			return true
		}
		return false
	}
	canDropJSSpace := func(prev, next byte) bool {
		if (prev == '"' || prev == '\'' || prev == '`') && isIdentStart(next) {
			return true
		}
		if isIdentPart(prev) && (next == '"' || next == '\'') {
			return true
		}
		if !isJSPunct(prev) && !isJSPunct(next) {
			return false
		}
		if isIdentPart(prev) && isIdentPart(next) {
			return false
		}
		switch prev {
		case '+':
			if next == '+' || next == '=' {
				return false
			}
		case '-':
			if next == '-' || next == '=' || next == '>' {
				return false
			}
		case '/':
			if next == '/' || next == '*' || next == '=' {
				return false
			}
		case '*':
			if next == '*' || next == '=' || next == '/' {
				return false
			}
		case '=':
			if next == '=' || next == '>' {
				return false
			}
		case '!':
			if next == '=' {
				return false
			}
		case '<':
			if next == '<' || next == '=' || next == '!' {
				return false
			}
		case '>':
			if next == '>' || next == '=' {
				return false
			}
		case '&':
			if next == '&' || next == '=' {
				return false
			}
		case '|':
			if next == '|' || next == '=' {
				return false
			}
		case '?':
			if next == '?' || next == '.' {
				return false
			}
		case '%', '^':
			if next == '=' {
				return false
			}
		case '#', '@':
			return false
		}
		if next == '#' || next == '@' {
			return false
		}
		if isIdentPart(prev) && next == '/' && exprAllowed {
			return false
		}
		return true
	}
	trimTrailingHSpace := func() {
		for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t' || out[len(out)-1] == '\r') {
			out = out[:len(out)-1]
		}
	}
	emitSafeNewline := func() {
		if lineStart {
			return
		}
		trimTrailingHSpace()
		if len(out) > 0 {
			last := out[len(out)-1]
			prev2 := byte(0)
			if len(out) >= 2 {
				prev2 = out[len(out)-2]
			}
			canElide := justClosedCtrlBlock || (afterCtrlBlockHead && last == ')') || last == '\n' || last == ';' || last == '{' || last == ',' || last == '(' || last == '[' || last == ':' || last == '=' || last == '?' ||
				(last == '&' && prev2 == '&') || (last == '|' && prev2 == '|') || (last == '>' && prev2 == '=')
			if !canElide {
				out = append(out, '\n')
			}
		}
		justClosedCtrlBlock = false
		lineStart = true
	}

	i := 0
	for i < n {
		c := src[i]
		if inBlock {
			if c == '\n' || c == '\r' {
				blockHasNewline = true
			}
			if c == '*' && i+1 < n && src[i+1] == '/' {
				inBlock = false
				i += 2
				if blockHasNewline {
					// Per ECMAScript spec, a multiline block comment acts as a
					// LineTerminator for ASI; preserve a single newline.
					if !lineStart {
						trimTrailingHSpace()
						if len(out) > 0 && out[len(out)-1] != '\n' {
							out = append(out, '\n')
						}
						lineStart = true
					}
				} else if !lineStart && len(out) > 0 {
					last := out[len(out)-1]
					if last != ' ' && last != '\t' && last != '\n' {
						out = append(out, ' ')
					}
				}
				continue
			}
			i++
			continue
		}
		if inStr != 0 {
			out = append(out, c)
			if c == '\\' && i+1 < n {
				// Handle CRLF line continuation (\r\n) as one escaped newline.
				if src[i+1] == '\r' && i+2 < n && src[i+2] == '\n' {
					out = append(out, '\r', '\n')
					i += 3
				} else {
					out = append(out, src[i+1])
					i += 2
				}
				continue
			}
			if c == inStr || c == '\n' {
				inStr = 0
				exprAllowed = false
				afterDot = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				justClosedCtrlBlock = false
				canStartSemiDrop = true
				lastSemiSafeDrop = false
				stmtStart = false
				inFuncDecl = false
			}
			i++
			continue
		}
		if inTemplateBody() {
			if c == '\\' && i+1 < n {
				out = append(out, c, src[i+1])
				i += 2
				continue
			}
			if c == '`' {
				out = append(out, c)
				tmplStack = tmplStack[:len(tmplStack)-1]
				exprAllowed = false
				afterDot = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				justClosedCtrlBlock = false
				canStartSemiDrop = true
				lastSemiSafeDrop = false
				stmtStart = false
				inFuncDecl = false
				lineStart = false
				i++
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '{' {
				out = append(out, '$', '{')
				tmplStack[len(tmplStack)-1] = 1
				exprAllowed = true
				afterDot = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				justClosedCtrlBlock = false
				canStartSemiDrop = false
				lastSemiSafeDrop = false
				stmtStart = false
				inFuncDecl = false
				lineStart = false
				i += 2
				continue
			}
			out = append(out, c)
			i++
			continue
		}

		// Normal JS code state.
		if c == '\r' {
			i++
			continue
		}
		if c == '\n' {
			emitSafeNewline()
			i++
			continue
		}
		if c == ' ' || c == '\t' {
			if lineStart {
				i++
				continue
			}
			if len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
				i++
				continue
			}
			if len(out) > 0 {
				p := i + 1
				for p < n && (src[p] == ' ' || src[p] == '\t') {
					p++
				}
				if p < n && src[p] != '\n' && src[p] != '\r' {
					prev := out[len(out)-1]
					next := src[p]
					isBlockStart := next == '/' && p+1 < n && src[p+1] == '*'
					if !isBlockStart && canDropJSSpace(prev, next) {
						i = p
						continue
					}
				}
			}
			out = append(out, ' ')
			i++
			continue
		}
		if c == '/' && i+1 < n {
			nxt := src[i+1]
			if nxt == '/' {
				for i < n && src[i] != '\n' {
					i++
				}
				if i < n && src[i] == '\n' {
					emitSafeNewline()
					i++
				}
				continue
			}
			if nxt == '*' {
				inBlock = true
				blockHasNewline = false
				i += 2
				continue
			}
			if exprAllowed {
				// Scan single-line regex literal /.../[flags].
				lineStart = false
				out = append(out, '/')
				i++
				inClass := false
				for i < n && src[i] != '\n' {
					rc := src[i]
					out = append(out, rc)
					if rc == '\\' && i+1 < n && src[i+1] != '\n' {
						out = append(out, src[i+1])
						i += 2
						continue
					}
					if rc == '[' {
						inClass = true
					} else if rc == ']' {
						inClass = false
					} else if rc == '/' && !inClass {
						i++
						break
					}
					i++
				}
				for i < n && isIdentPart(src[i]) {
					out = append(out, src[i])
					i++
				}
				exprAllowed = false
				afterDot = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				afterFuncExprHead = false
				justClosedCtrlBlock = false
				justClosedDecl = 0
				canStartSemiDrop = true
				lastSemiSafeDrop = false
				stmtStart = false
				inFuncDecl = false
				inFuncExpr = false
				continue
			}
		}

		if lineStart && len(out) >= 2 && out[len(out)-1] == '\n' {
			prev := out[len(out)-2]
			prev2 := byte(0)
			if len(out) >= 3 {
				prev2 = out[len(out)-3]
			}
			if c == ':' || c == '}' || c == ')' || c == ']' || c == ',' || c == ';' ||
				(c == '.' && prev != '.' && !(prev >= '0' && prev <= '9') && (i+1 >= n || src[i+1] != '.')) ||
				(c == '?' && i+1 < n && (src[i+1] == ' ' || src[i+1] == '\t' || src[i+1] == '.' || (src[i+1] == '?' && (i+2 >= n || src[i+2] != '='))) && prev != '?') ||
				(c == '&' && i+1 < n && src[i+1] == '&' && (i+2 >= n || src[i+2] != '=') && prev != '&') ||
				(c == '|' && prev != '|' && (i+1 >= n || (src[i+1] != '=' && !(src[i+1] == '|' && i+2 < n && src[i+2] == '=')))) ||
				(c == '=' && i+1 < n && src[i+1] == '=' && prev != '=' && prev != '!' && prev != '<' && prev != '>') ||
				(c == '!' && i+1 < n && src[i+1] == '=' && prev != '!') ||
				(prev == '+' && prev2 != '+' && c != '+' && c != '=') ||
				(prev == '-' && prev2 != '-' && c != '-' && c != '=') ||
				(prev == '>' && c != '>' && c != '=') ||
				prev == '*' || prev == '%' || prev == '^' || prev == '<' {
				out = out[:len(out)-1]
			}
		}
		if len(out) > 0 && out[len(out)-1] == '\n' {
			justClosedDecl = 0
			for len(activeDecls) > 0 {
				top := activeDecls[len(activeDecls)-1]
				if top.braceDepth == len(braceStack) && top.parenDepth == len(parenStack) && top.bracketDepth == bracketDepth {
					activeDecls = activeDecls[:len(activeDecls)-1]
				} else {
					break
				}
			}
		}
		lineStart = false
		justClosedCtrlBlock = false
		if c == '\'' || c == '"' {
			inStr = c
			out = append(out, c)
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			justClosedDecl = 0
			canStartSemiDrop = false
			lastSemiSafeDrop = false
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			i++
			continue
		}
		if c == '`' {
			if exprAllowed && len(out) >= 2 && out[len(out)-1] == ' ' && isIdentPart(out[len(out)-2]) {
				// Reserved expression keywords (return, throw, case, typeof, etc.) cannot tag
				// template literals, so eliding the space before `` ` `` is always spec-safe.
				out = out[:len(out)-1]
			}
			tmplStack = append(tmplStack, 0)
			out = append(out, c)
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			justClosedDecl = 0
			canStartSemiDrop = false
			lastSemiSafeDrop = false
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			afterNewKw = false
			i++
			continue
		}
		if c == '{' {
			afterNewKw = false
			if len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] > 0 {
				tmplStack[len(tmplStack)-1]++
			}
			isArrowBody := len(out) >= 2 && out[len(out)-2] == '=' && out[len(out)-1] == '>'
			isBlock := afterCtrlBlockHead
			braceStack = append(braceStack, isBlock)
			afterCtrlBlockHead = false
			stmtStart = isBlock || isArrowBody || afterFuncExprHead
			afterFuncExprHead = false
			justClosedDecl = 0
			exprAllowed = true
			afterDot = false
			lastKwParen = 0
			canStartSemiDrop = false
			lastSemiSafeDrop = false
			inFuncDecl = false
			inFuncExpr = false
			out = append(out, c)
			i++
			continue
		}
		if c == '}' {
			if lastSemiSafeDrop && len(out) > 0 && out[len(out)-1] == ';' {
				out = out[:len(out)-1]
			} else if len(out) >= 2 && out[len(out)-1] == ',' && out[len(out)-2] != '{' && out[len(out)-2] != ',' {
				out = out[:len(out)-1]
			}
			out = append(out, c)
			exprAllowed = true
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			justClosedDecl = 0
			canStartSemiDrop = true
			lastSemiSafeDrop = false
			inFuncDecl = false
			inFuncExpr = false
			afterNewKw = false
			if len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] > 0 {
				tmplStack[len(tmplStack)-1]--
				if tmplStack[len(tmplStack)-1] > 0 && len(braceStack) > 0 {
					justClosedCtrlBlock = braceStack[len(braceStack)-1]
					braceStack = braceStack[:len(braceStack)-1]
				}
			} else if len(braceStack) > 0 {
				justClosedCtrlBlock = braceStack[len(braceStack)-1]
				braceStack = braceStack[:len(braceStack)-1]
			}
			for len(activeDecls) > 0 && activeDecls[len(activeDecls)-1].braceDepth > len(braceStack) {
				activeDecls = activeDecls[:len(activeDecls)-1]
			}
			stmtStart = justClosedCtrlBlock
			i++
			continue
		}
		lastSemiSafeDrop = false
		if c == '(' {
			afterNewKw = false
			if inFuncDecl {
				parenStack = append(parenStack, 2)
				inFuncDecl = false
			} else if inFuncExpr {
				parenStack = append(parenStack, 3)
				inFuncExpr = false
			} else {
				parenStack = append(parenStack, lastKwParen)
			}
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			justClosedDecl = 0
			canStartSemiDrop = false
			stmtStart = false
			exprAllowed = true
			afterDot = false
			out = append(out, c)
			i++
			continue
		}
		if c == ')' {
			if len(out) >= 2 && out[len(out)-1] == ',' && out[len(out)-2] != '(' && out[len(out)-2] != ',' {
				out = out[:len(out)-1]
			}
			var pKind byte
			if len(parenStack) > 0 {
				pKind = parenStack[len(parenStack)-1]
				parenStack = parenStack[:len(parenStack)-1]
			}
			for len(activeDecls) > 0 && activeDecls[len(activeDecls)-1].parenDepth > len(parenStack) {
				activeDecls = activeDecls[:len(activeDecls)-1]
			}
			exprAllowed = pKind == 1
			afterCtrlBlockHead = pKind == 1 || pKind == 2
			afterFuncExprHead = pKind == 3
			justClosedDecl = 0
			canStartSemiDrop = pKind == 0
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			afterDot = false
			lastKwParen = 0
			afterNewKw = false
			out = append(out, c)
			i++
			continue
		}
		if isIdentStart(c) {
			start := i
			for i < n && isIdentPart(src[i]) {
				i++
			}
			word := src[start:i]
			prevClosedDecl := justClosedDecl
			justClosedDecl = 0
			if stmtStart && !afterDot && !inFuncDecl && !inFuncExpr && (len(word) == 5 && string(word) == "const" || len(word) == 3 && string(word) == "let") {
				dk := byte(1)
				if len(word) == 3 {
					dk = 2
				}
				if nextPos, ok := declLookaheadOK(dk, i); ok {
					if prevClosedDecl == dk && len(out) > 0 && out[len(out)-1] == ';' {
						out[len(out)-1] = ','
						i = nextPos
						activeDecls = append(activeDecls, declFrame{kind: dk, braceDepth: len(braceStack), parenDepth: len(parenStack), bracketDepth: bracketDepth})
						exprAllowed = false
						afterDot = false
						lastKwParen = 0
						afterCtrlBlockHead = false
						afterFuncExprHead = false
						canStartSemiDrop = false
						stmtStart = false
						inFuncDecl = false
						inFuncExpr = false
						afterNewKw = false
						continue
					}
					activeDecls = append(activeDecls, declFrame{kind: dk, braceDepth: len(braceStack), parenDepth: len(parenStack), bracketDepth: bracketDepth})
				}
			}
			foldedLit := false
			isTrue := len(word) == 4 && string(word) == "true"
			isFalse := len(word) == 5 && string(word) == "false"
			isUndef := !afterNewKw && len(word) == 9 && string(word) == "undefined"
			if !afterDot && exprAllowed && (isTrue || isFalse || isUndef) {
				var prevNS byte
				for k := len(out) - 1; k >= 0; k-- {
					if b := out[k]; b != ' ' && b != '\t' && b != '\n' && b != '\r' {
						prevNS = b
						break
					}
				}
				p := i
				for p < n && (src[p] == ' ' || src[p] == '\t' || src[p] == '\n' || src[p] == '\r') {
					p++
				}
				var next, next2 byte
				if p < n {
					next = src[p]
					if p+1 < n {
						next2 = src[p+1]
					}
				}
				safeLit := next != '.' && next != '[' && next != '(' && next != '`' && next != '*' &&
					!(next == '?' && next2 == '.') &&
					!(next == '=' && next2 != '=') &&
					!(next == '/' && (next2 == '*' || next2 == '/')) &&
					!(next == ':' && (prevNS == '{' || prevNS == ',' || prevNS == ';' || prevNS == '}' || prevNS == 0)) &&
					!((prevNS == '{' || prevNS == '}' || prevNS == ';' || prevNS == 0) && (next == ';' || next == '}' || next == '=' || next == '(' || next == ':'))
				if safeLit {
					if isUndef {
						out = append(out, "void 0"...)
					} else {
						if len(out) >= 2 && out[len(out)-1] == ' ' && out[len(out)-2] != '<' && canDropJSSpace(out[len(out)-2], '!') {
							out = out[:len(out)-1]
						}
						if isTrue {
							out = append(out, '!', '0')
						} else {
							out = append(out, '!', '1')
						}
					}
					foldedLit = true
				}
			}
			if !foldedLit {
				out = append(out, word...)
			}
			if afterDot {
				exprAllowed = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				afterFuncExprHead = false
				canStartSemiDrop = true
				stmtStart = false
				inFuncDecl = false
				inFuncExpr = false
				afterNewKw = false
				afterDot = false
			} else {
				wlen := len(word)
				if wlen <= len(identBuf) {
					copy(identBuf[:wlen], word)
					wstr := string(identBuf[:wlen])
					exprAllowed = isRegexKeyword(identBuf[:wlen])
					afterNewKw = wstr == "new"
					// Preserve `for await (...)` header flag across `await`.
					if !(lastKwParen == 1 && wstr == "await") {
						lastKwParen = condParenKind(identBuf[:wlen])
					}
					afterCtrlBlockHead = isDirectCtrlBlockKw(identBuf[:wlen])
					afterFuncExprHead = false
					canStartSemiDrop = !afterCtrlBlockHead
					if inFuncDecl || inFuncExpr {
						// Function name identifier; keep inFuncDecl/inFuncExpr until `(`.
						stmtStart = false
					} else if wstr == "function" {
						if stmtStart {
							inFuncDecl = true
						} else {
							inFuncExpr = true
						}
						stmtStart = false
					} else if stmtStart && wstr == "async" {
						// Keep stmtStart across `async function ...`.
					} else {
						stmtStart = false
					}
				} else {
					exprAllowed = false
					lastKwParen = 0
					afterCtrlBlockHead = false
					afterFuncExprHead = false
					canStartSemiDrop = true
					stmtStart = false
					afterNewKw = false
					// Keep inFuncDecl/inFuncExpr if it's a long function name (>16 chars).
				}
			}
			continue
		}
		justClosedDecl = 0
		if c == ']' {
			if len(out) >= 2 && out[len(out)-1] == ',' && out[len(out)-2] != '[' && out[len(out)-2] != ',' {
				out = out[:len(out)-1]
			}
			if bracketDepth > 0 {
				bracketDepth--
			}
			for len(activeDecls) > 0 && activeDecls[len(activeDecls)-1].bracketDepth > bracketDepth {
				activeDecls = activeDecls[:len(activeDecls)-1]
			}
			out = append(out, c)
			exprAllowed = false
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = true
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			afterNewKw = false
			i++
			continue
		}
		if c >= '0' && c <= '9' {
			if c == '0' && !afterDot && i+2 < n && src[i+1] == '.' && src[i+2] >= '0' && src[i+2] <= '9' &&
				(len(out) == 0 || (!isIdentPart(out[len(out)-1]) && out[len(out)-1] != '.' && out[len(out)-1] != '?')) {
				// Shorten leading-zero fractional literal `0.5` -> `.5`.
				i++
				continue
			}
			out = append(out, c)
			exprAllowed = false
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = true
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			afterNewKw = false
			i++
			continue
		}
		if c == '.' {
			if i+2 < n && src[i+1] == '.' && src[i+2] == '.' {
				out = append(out, '.', '.', '.')
				exprAllowed = true
				afterDot = false
				lastKwParen = 0
				afterCtrlBlockHead = false
				afterFuncExprHead = false
				canStartSemiDrop = false
				stmtStart = false
				inFuncDecl = false
				inFuncExpr = false
				i += 3
				continue
			}
			out = append(out, c)
			exprAllowed = false
			afterDot = true
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = false
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			i++
			continue
		}
		if c == '?' && i+1 < n && src[i+1] == '.' && (i+2 >= n || src[i+2] < '0' || src[i+2] > '9') {
			out = append(out, '?', '.')
			exprAllowed = false
			afterDot = true
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = false
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			i += 2
			continue
		}
		if c == '#' {
			out = append(out, c)
			exprAllowed = false
			afterDot = true
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = false
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			i++
			continue
		}
		if (c == '+' && i+1 < n && src[i+1] == '+') || (c == '-' && i+1 < n && src[i+1] == '-') {
			out = append(out, c, c)
			// Preserve exprAllowed: postfix x++ keeps false, prefix ++x keeps true.
			afterDot = false
			lastKwParen = 0
			afterCtrlBlockHead = false
			afterFuncExprHead = false
			canStartSemiDrop = true
			stmtStart = false
			inFuncDecl = false
			inFuncExpr = false
			i += 2
			continue
		}
		out = append(out, c)
		if c == '[' {
			bracketDepth++
		}
		afterDot = false
		lastKwParen = 0
		afterNewKw = false
		afterCtrlBlockHead = false
		afterFuncExprHead = false
		if c == ';' {
			lastSemiSafeDrop = canStartSemiDrop
			canStartSemiDrop = false
			stmtStart = true
			inFuncDecl = false
			inFuncExpr = false
			if len(activeDecls) > 0 {
				top := activeDecls[len(activeDecls)-1]
				if top.braceDepth == len(braceStack) && top.parenDepth == len(parenStack) && top.bracketDepth == bracketDepth {
					activeDecls = activeDecls[:len(activeDecls)-1]
					justClosedDecl = top.kind
				}
			}
		} else {
			canStartSemiDrop = false
			stmtStart = false
			if !((inFuncDecl || inFuncExpr) && c == '*') {
				inFuncDecl = false
				inFuncExpr = false
			}
		}
		// Punctuators/operators after which a regex literal can start.
		switch c {
		case '[', ',', ';', ':', '?', '=', '!', '&', '|', '^', '~', '+', '-', '*', '%', '<', '>', '/':
			exprAllowed = true
		}
		i++
	}
	trimTrailingHSpace()
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return out
}

// scanDoubleQuotedRaw parses a double-quoted JS string literal starting at
// src[pos] == '"' and returns its raw unquoted interior (preserving escapes)
// plus the index immediately after the closing '"'.
func scanDoubleQuotedRaw(src []byte, pos int) (string, int, bool) {
	n := len(src)
	if pos >= n || src[pos] != '"' {
		return "", pos, false
	}
	i := pos + 1
	for i < n {
		c := src[i]
		if c == '\\' && i+1 < n {
			i += 2
			continue
		}
		if c == '"' {
			return string(src[pos+1 : i]), i + 1, true
		}
		if c == '\n' || c == '\r' {
			return "", pos, false
		}
		i++
	}
	return "", pos, false
}

// parseI18nObjectSection parses top-level "key": "value" string entries inside
// a `{ ... }` dictionary literal starting at src[openBrace] == '{'.
func parseI18nObjectSection(src []byte, openBrace int) (map[string]string, int) {
	n := len(src)
	if openBrace < 0 || openBrace >= n || src[openBrace] != '{' {
		return nil, openBrace
	}
	res := make(map[string]string, 2048)
	depth := 1
	i := openBrace + 1
	for i < n && depth > 0 {
		c := src[i]
		if c == '/' && i+1 < n && src[i+1] == '/' {
			for i < n && src[i] != '\n' {
				i++
			}
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			i += 2
			for i+1 < n && !(src[i] == '*' && src[i+1] == '/') {
				i++
			}
			if i+1 < n {
				i += 2
			}
			continue
		}
		if c == '{' {
			depth++
			i++
			continue
		}
		if c == '}' {
			depth--
			i++
			continue
		}
		if depth == 1 && c == '"' {
			key, next, ok := scanDoubleQuotedRaw(src, i)
			if !ok {
				i++
				continue
			}
			p := next
			for p < n && (src[p] == ' ' || src[p] == '\t' || src[p] == '\r' || src[p] == '\n') {
				p++
			}
			if p < n && src[p] == ':' {
				p++
				for p < n && (src[p] == ' ' || src[p] == '\t' || src[p] == '\r' || src[p] == '\n') {
					p++
				}
				if val, afterVal, okVal := scanDoubleQuotedRaw(src, p); okVal {
					res[key] = val
					i = afterVal
					continue
				}
			}
			i = next
			continue
		}
		if c == '"' || c == '\'' {
			q := c
			i++
			for i < n {
				if src[i] == '\\' && i+1 < n {
					i += 2
					continue
				}
				if src[i] == q {
					i++
					break
				}
				i++
			}
			continue
		}
		i++
	}
	return res, i
}

// parseI18nDuplicateZhMap extracts key -> rawZhString entries present in both
// D.zh and D.en of web/i18n.js. Only non-empty entries present in both locales
// are eligible for redundant fallback elision in served /app.js.
func parseI18nDuplicateZhMap(i18nSrc []byte) map[string]string {
	dIdx := bytes.Index(i18nSrc, []byte("const D = {"))
	if dIdx < 0 {
		dIdx = bytes.Index(i18nSrc, []byte("const D={"))
	}
	if dIdx < 0 {
		return nil
	}
	findSection := func(start int, label string) (map[string]string, int) {
		p := start
		needle := []byte(label + ":")
		for p < len(i18nSrc) {
			idx := bytes.Index(i18nSrc[p:], needle)
			if idx < 0 {
				return nil, p
			}
			pos := p + idx
			if pos > 0 && ((i18nSrc[pos-1] >= 'a' && i18nSrc[pos-1] <= 'z') || (i18nSrc[pos-1] >= 'A' && i18nSrc[pos-1] <= 'Z') || i18nSrc[pos-1] == '_') {
				p = pos + len(needle)
				continue
			}
			q := pos + len(needle)
			for q < len(i18nSrc) && (i18nSrc[q] == ' ' || i18nSrc[q] == '\t' || i18nSrc[q] == '\r' || i18nSrc[q] == '\n') {
				q++
			}
			if q < len(i18nSrc) && i18nSrc[q] == '{' {
				return parseI18nObjectSection(i18nSrc, q)
			}
			p = pos + len(needle)
		}
		return nil, start
	}
	zhMap, afterZh := findSection(dIdx, "zh")
	if len(zhMap) == 0 {
		return nil
	}
	enMap, _ := findSection(afterZh, "en")
	if len(enMap) == 0 {
		return nil
	}
	out := make(map[string]string, len(zhMap))
	for k, v := range zhMap {
		if v == "" {
			continue
		}
		if _, hasEn := enMap[k]; hasEn {
			out[k] = v
		}
	}
	return out
}

// stripServedI18nFallbacks removes redundant second-argument Chinese fallback
// literals from `tx("key","exact_zh")` and `tx("key","exact_zh",vars)` calls in
// already-stripped served JS when `key` exists in both locales of i18n.js with
// the exact same Chinese string. It tracks strings, template literals, regex
// literals, and member access (`.tx`) so non-call text is never altered.
func stripServedI18nFallbacks(src []byte, zhMap map[string]string) []byte {
	if len(zhMap) == 0 || len(src) == 0 {
		return src
	}
	n := len(src)
	out := make([]byte, 0, n)
	var tmplStack []int
	var parenStack []byte
	var inStr byte
	exprAllowed := true
	afterDot := false
	var lastKwParen byte

	isIdentStart := func(c byte) bool {
		return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$' || c >= 0x80
	}
	isIdentPart := func(c byte) bool {
		return isIdentStart(c) || (c >= '0' && c <= '9')
	}
	isRegexKw := func(w []byte) bool {
		switch string(w) {
		case "return", "typeof", "void", "delete", "in", "instanceof", "new",
			"throw", "case", "of", "yield", "await", "else", "do",
			"export", "default", "extends":
			return true
		}
		return false
	}
	inTemplateBody := func() bool {
		return len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] == 0
	}

	i := 0
	for i < n {
		c := src[i]
		if inStr != 0 {
			out = append(out, c)
			if c == '\\' && i+1 < n {
				out = append(out, src[i+1])
				i += 2
				continue
			}
			if c == inStr || c == '\n' {
				inStr = 0
				exprAllowed = false
				afterDot = false
				lastKwParen = 0
			}
			i++
			continue
		}
		if inTemplateBody() {
			if c == '\\' && i+1 < n {
				out = append(out, c, src[i+1])
				i += 2
				continue
			}
			if c == '`' {
				out = append(out, c)
				tmplStack = tmplStack[:len(tmplStack)-1]
				exprAllowed = false
				afterDot = false
				lastKwParen = 0
				i++
				continue
			}
			if c == '$' && i+1 < n && src[i+1] == '{' {
				out = append(out, '$', '{')
				tmplStack[len(tmplStack)-1] = 1
				exprAllowed = true
				afterDot = false
				lastKwParen = 0
				i += 2
				continue
			}
			out = append(out, c)
			i++
			continue
		}
		if c == '/' && exprAllowed {
			out = append(out, '/')
			i++
			inClass := false
			for i < n && src[i] != '\n' {
				rc := src[i]
				out = append(out, rc)
				if rc == '\\' && i+1 < n && src[i+1] != '\n' {
					out = append(out, src[i+1])
					i += 2
					continue
				}
				if rc == '[' {
					inClass = true
				} else if rc == ']' {
					inClass = false
				} else if rc == '/' && !inClass {
					i++
					break
				}
				i++
			}
			for i < n && isIdentPart(src[i]) {
				out = append(out, src[i])
				i++
			}
			exprAllowed = false
			afterDot = false
			lastKwParen = 0
			continue
		}
		if c == '\'' || c == '"' {
			inStr = c
			out = append(out, c)
			afterDot = false
			lastKwParen = 0
			i++
			continue
		}
		if c == '`' {
			tmplStack = append(tmplStack, 0)
			out = append(out, c)
			afterDot = false
			lastKwParen = 0
			i++
			continue
		}
		if c == '{' {
			if len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] > 0 {
				tmplStack[len(tmplStack)-1]++
			}
			out = append(out, c)
			exprAllowed = true
			afterDot = false
			lastKwParen = 0
			i++
			continue
		}
		if c == '}' {
			if len(tmplStack) > 0 && tmplStack[len(tmplStack)-1] > 0 {
				tmplStack[len(tmplStack)-1]--
			}
			out = append(out, c)
			exprAllowed = true
			afterDot = false
			lastKwParen = 0
			i++
			continue
		}
		if c == '(' {
			parenStack = append(parenStack, lastKwParen)
			lastKwParen = 0
			exprAllowed = true
			afterDot = false
			out = append(out, c)
			i++
			continue
		}
		if c == ')' {
			var pk byte
			if len(parenStack) > 0 {
				pk = parenStack[len(parenStack)-1]
				parenStack = parenStack[:len(parenStack)-1]
			}
			exprAllowed = pk == 1
			afterDot = false
			lastKwParen = 0
			out = append(out, c)
			i++
			continue
		}
		if isIdentStart(c) {
			start := i
			for i < n && isIdentPart(src[i]) {
				i++
			}
			word := src[start:i]
			if !afterDot && len(word) == 2 && word[0] == 't' && word[1] == 'x' {
				p := i
				for p < n && (src[p] == ' ' || src[p] == '\t') {
					p++
				}
				if p < n && src[p] == '(' {
					p++
					for p < n && (src[p] == ' ' || src[p] == '\t') {
						p++
					}
					if key, afterKey, okK := scanDoubleQuotedRaw(src, p); okK {
						if wantZh, has := zhMap[key]; has {
							q := afterKey
							for q < n && (src[q] == ' ' || src[q] == '\t') {
								q++
							}
							if q < n && src[q] == ',' {
								q++
								for q < n && (src[q] == ' ' || src[q] == '\t') {
									q++
								}
								if fb, afterFb, okFb := scanDoubleQuotedRaw(src, q); okFb && fb == wantZh {
									r := afterFb
									for r < n && (src[r] == ' ' || src[r] == '\t') {
										r++
									}
									if r < n && src[r] == ')' {
										out = append(out, "tx(\""...)
										out = append(out, key...)
										out = append(out, "\")"...)
										i = r + 1
										exprAllowed = false
										afterDot = false
										lastKwParen = 0
										continue
									}
									if r < n && src[r] == ',' {
										out = append(out, "tx(\""...)
										out = append(out, key...)
										out = append(out, "\",\"\","...)
										parenStack = append(parenStack, 0)
										i = r + 1
										exprAllowed = true
										afterDot = false
										lastKwParen = 0
										continue
									}
								}
							}
						}
					}
				}
			}
			out = append(out, word...)
			if afterDot {
				exprAllowed = false
				lastKwParen = 0
				afterDot = false
			} else {
				exprAllowed = isRegexKw(word)
				switch string(word) {
				case "if", "while", "for", "with":
					lastKwParen = 1
				case "await":
					// keep lastKwParen across `for await (...)`
				default:
					lastKwParen = 0
				}
			}
			continue
		}
		if c == '.' {
			out = append(out, c)
			afterDot = !(i+2 < n && src[i+1] == '.' && src[i+2] == '.')
			exprAllowed = !afterDot
			lastKwParen = 0
			i++
			continue
		}
		if c == '?' && i+1 < n && src[i+1] == '.' && (i+2 >= n || src[i+2] < '0' || src[i+2] > '9') {
			out = append(out, '?', '.')
			afterDot = true
			exprAllowed = false
			lastKwParen = 0
			i += 2
			continue
		}
		out = append(out, c)
		if c != ' ' && c != '\t' && c != '\n' && c != '\r' {
			afterDot = false
			lastKwParen = 0
			switch c {
			case '[', ',', ';', ':', '?', '=', '!', '&', '|', '^', '~', '+', '-', '*', '%', '<', '>':
				exprAllowed = true
			case ']':
				exprAllowed = false
			default:
				if c >= '0' && c <= '9' {
					exprAllowed = false
				}
			}
		}
		i++
	}
	return out
}

func isCSSWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') ||
		b == '_' || b == '-' || b == '%' || b >= 0x80
}

// stripServedCSS removes CSS /* ... */ comments, blank lines, and redundant
// whitespace outside quoted strings and unquoted url(...) values while keeping
// spaces required by calc()/min()/max()/clamp() operators (`+`, `-`, `*`, `/`),
// media-query keywords (`and (`), descendant pseudo-selectors (`.a :is(...)`),
// and custom property space values (`--x: ;`).
func stripServedCSS(src []byte) []byte {
	n := len(src)
	out := make([]byte, 0, n)
	var inStr byte
	pendingSpace := false

	endsWithURLOpen := func() bool {
		if len(out) < 4 {
			return false
		}
		k := len(out)
		if out[k-1] != '(' ||
			(out[k-2] != 'l' && out[k-2] != 'L') ||
			(out[k-3] != 'r' && out[k-3] != 'R') ||
			(out[k-4] != 'u' && out[k-4] != 'U') {
			return false
		}
		if k > 4 && isCSSWordByte(out[k-5]) {
			return false
		}
		return true
	}

	isHexDigit := func(b byte) bool {
		return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F')
	}
	hexEq := func(a, b byte) bool {
		if a >= 'A' && a <= 'F' {
			a += 'a' - 'A'
		}
		if b >= 'A' && b <= 'F' {
			b += 'a' - 'A'
		}
		return a == b
	}

	i := 0
	for i < n {
		c := src[i]
		if inStr != 0 {
			out = append(out, c)
			if c == '\\' && i+1 < n {
				out = append(out, src[i+1])
				i += 2
				continue
			}
			if c == inStr {
				inStr = 0
			}
			i++
			continue
		}
		if c == '/' && i+1 < n && src[i+1] == '*' {
			prevWord := len(out) > 0 && isCSSWordByte(out[len(out)-1])
			i += 2
			for i < n {
				if src[i] == '*' && i+1 < n && src[i+1] == '/' {
					i += 2
					break
				}
				i++
			}
			if prevWord && i < n && isCSSWordByte(src[i]) {
				pendingSpace = true
			}
			continue
		}
		if c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' {
			pendingSpace = true
			i++
			continue
		}
		// Drop trailing ';' immediately before '}'.
		if c == '}' && len(out) > 0 && out[len(out)-1] == ';' {
			out = out[:len(out)-1]
			pendingSpace = false
		}
		if pendingSpace && len(out) > 0 {
			prev := out[len(out)-1]
			if prev == ':' && (c == ';' || c == '}') {
				// Preserve CSS custom property space values such as `--flag: ;`.
				out = append(out, ' ')
			} else {
				// Never strip space before `:` (descendant pseudo-selectors like
				// `.a :hover` / `#v-collie :is(...)`), around `+ - * /` (calc()),
				// or before `(` / after `)` (`and (`, `translateX(1px) scale(2)`).
				omit := prev == '{' || prev == '}' || prev == ';' || prev == ',' || prev == '>' || prev == '~' || prev == ':' || prev == '(' ||
					c == '{' || c == '}' || c == ';' || c == ',' || c == '>' || c == '~' || c == ')' || c == '!'
				if !omit {
					out = append(out, ' ')
				}
			}
		}
		pendingSpace = false
		if c == '\'' || c == '"' {
			inStr = c
		}
		if c == '#' && i+6 < n && len(out) > 0 && (out[len(out)-1] == ':' || out[len(out)-1] == ' ' || out[len(out)-1] == ',' || out[len(out)-1] == '(') &&
			isHexDigit(src[i+1]) && isHexDigit(src[i+2]) && isHexDigit(src[i+3]) && isHexDigit(src[i+4]) && isHexDigit(src[i+5]) && isHexDigit(src[i+6]) &&
			(i+7 == n || !isCSSWordByte(src[i+7])) &&
			hexEq(src[i+1], src[i+2]) && hexEq(src[i+3], src[i+4]) && hexEq(src[i+5], src[i+6]) {
			out = append(out, '#', src[i+1], src[i+3], src[i+5])
			i += 7
			continue
		}
		out = append(out, c)
		i++

		// Preserve unquoted url(...) values verbatim (only trimming outer spaces).
		if c == '(' && endsWithURLOpen() {
			p := i
			for p < n && (src[p] == ' ' || src[p] == '\t' || src[p] == '\n' || src[p] == '\r' || src[p] == '\f') {
				p++
			}
			if p < n && src[p] != '\'' && src[p] != '"' {
				i = p
				urlStart := len(out)
				for i < n {
					uc := src[i]
					if uc == '\\' && i+1 < n {
						out = append(out, uc, src[i+1])
						i += 2
						continue
					}
					if uc == ')' {
						for len(out) > urlStart && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t' || out[len(out)-1] == '\n' || out[len(out)-1] == '\r' || out[len(out)-1] == '\f') {
							out = out[:len(out)-1]
						}
						out = append(out, ')')
						i++
						break
					}
					out = append(out, uc)
					i++
				}
			}
		}
	}
	return out
}

// stripServedHTML removes HTML comments (<!-- ... -->), blank lines, leading
// indentation, and trailing spaces while preserving <script>, <style>, <pre>,
// and <textarea> inner content and quoted tag attributes verbatim.
func stripServedHTML(src []byte) []byte {
	n := len(src)
	out := make([]byte, 0, n)
	rawTag := ""
	inTag := false
	curTagBlock := false
	lastTagBlock := false
	var attrQuote byte
	lineStart := true

	matchTagName := func(pos int, tag string) bool {
		if pos+len(tag) > n {
			return false
		}
		for k := 0; k < len(tag); k++ {
			b := src[pos+k]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != tag[k] {
				return false
			}
		}
		if pos+len(tag) == n {
			return true
		}
		sep := src[pos+len(tag)]
		return sep == '>' || sep == ' ' || sep == '\t' || sep == '\n' || sep == '\r' || sep == '/'
	}

	isBlockTagAt := func(pos int) bool {
		if pos >= n || src[pos] != '<' {
			return false
		}
		p := pos + 1
		isClose := p < n && src[p] == '/'
		if isClose {
			p++
			if matchTagName(p, "svg") || matchTagName(p, "body") {
				return true
			}
		}
		for _, tag := range []string{
			"div", "section", "nav", "aside", "header", "footer", "main", "dialog",
			"form", "ul", "ol", "li", "tr", "thead", "tbody", "tfoot", "table", "template",
			"head", "meta", "link", "script", "style", "p", "h1", "h2", "h3", "h4",
			"h5", "h6", "fieldset", "legend", "article", "details", "summary", "hr", "title", "html",
			"search", "dl", "dt", "dd", "figure", "figcaption", "menu", "noscript",
			"option", "optgroup", "path", "circle", "rect", "ellipse", "line", "polyline", "polygon",
			"g", "defs", "stop", "clippath", "lineargradient", "radialgradient", "symbol", "use", "mask", "filter",
		} {
			if matchTagName(p, tag) {
				return true
			}
		}
		return false
	}

	i := 0
	for i < n {
		if rawTag != "" {
			if src[i] == '<' && i+2 < n && src[i+1] == '/' && matchTagName(i+2, rawTag) {
				for i < n && src[i] != '>' {
					out = append(out, src[i])
					i++
				}
				if i < n {
					out = append(out, '>')
					i++
				}
				rawTag = ""
				lastTagBlock = false
				lineStart = false
				continue
			}
			out = append(out, src[i])
			i++
			continue
		}

		c := src[i]
		if attrQuote != 0 {
			out = append(out, c)
			if c == attrQuote {
				attrQuote = 0
			}
			i++
			continue
		}
		if inTag {
			if c == '\'' || c == '"' {
				attrQuote = c
				out = append(out, c)
				lineStart = false
				i++
				continue
			}
			if c == ' ' || c == '\t' || c == '\n' || c == '\r' {
				for i < n && (src[i] == ' ' || src[i] == '\t' || src[i] == '\n' || src[i] == '\r') {
					i++
				}
				if i < n && src[i] != '>' && len(out) > 0 && out[len(out)-1] != ' ' && out[len(out)-1] != '<' {
					out = append(out, ' ')
				}
				lineStart = false
				continue
			}
			if c == '>' {
				inTag = false
				lastTagBlock = curTagBlock
				curTagBlock = false
				out = append(out, c)
				lineStart = false
				i++
				continue
			}
		} else if c == '<' && i+4 <= n && src[i+1] == '!' && src[i+2] == '-' && src[i+3] == '-' {
			if end := bytes.Index(src[i+4:], []byte("-->")); end >= 0 {
				i = i + 4 + end + 3
				continue
			}
		}

		if c == '\r' {
			i++
			continue
		}
		if c == '\n' {
			if !lineStart {
				for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
					out = out[:len(out)-1]
				}
				p := i + 1
				for p < n && (src[p] == ' ' || src[p] == '\t' || src[p] == '\r' || src[p] == '\n') {
					p++
				}
				canElideBlockNl := len(out) > 0 && out[len(out)-1] == '>' &&
					!bytes.HasSuffix(out, []byte("<body>")) &&
					!(p < n && src[p] == '<' && matchTagName(p+1, "body")) &&
					(isBlockTagAt(p) || (lastTagBlock && p < n && src[p] == '<'))
				if !canElideBlockNl && len(out) > 0 && out[len(out)-1] != '\n' {
					out = append(out, '\n')
				}
				lineStart = true
			}
			i++
			continue
		}
		if (c == ' ' || c == '\t') && lineStart {
			i++
			continue
		}

		lineStart = false
		if !inTag && c == '<' {
			matchedRaw := ""
			for _, tag := range []string{"script", "style", "pre", "textarea"} {
				if matchTagName(i+1, tag) {
					matchedRaw = tag
					break
				}
			}
			if matchedRaw != "" {
				var q byte
				selfClosing := false
				for i < n {
					tc := src[i]
					out = append(out, tc)
					i++
					if q != 0 {
						if tc == q {
							q = 0
						}
						continue
					}
					if tc == '\'' || tc == '"' {
						q = tc
						continue
					}
					if tc == '>' {
						if len(out) >= 2 && out[len(out)-2] == '/' {
							selfClosing = true
						}
						break
					}
				}
				if !selfClosing {
					rawTag = matchedRaw
				}
				continue
			}
			if i+1 < n && ((src[i+1] >= 'a' && src[i+1] <= 'z') || (src[i+1] >= 'A' && src[i+1] <= 'Z') || src[i+1] == '/') {
				inTag = true
				curTagBlock = isBlockTagAt(i)
			} else {
				lastTagBlock = false
			}
		} else if !inTag {
			lastTagBlock = false
		}
		out = append(out, c)
		i++
	}
	for len(out) > 0 && (out[len(out)-1] == ' ' || out[len(out)-1] == '\t') {
		out = out[:len(out)-1]
	}
	if len(out) > 0 && out[len(out)-1] != '\n' {
		out = append(out, '\n')
	}
	return out
}

// stripServedHTMLI18nAttrs elides redundant static title, aria-label, and
// placeholder attributes from served HTML opening tags when the same tag
// carries a matching data-i18n-title, data-i18n-aria, or data-i18n-placeholder
// key present in both locales of i18n.js with the exact same Chinese string.
// Synchronous /i18n.js executes CollieI18n.applyDOM(document) before /app.js
// reveals #login or #app, repopulating every elided attribute identically.
// Raw-text bodies (<script>, <style>, <pre>, <textarea>) and <template>
// subtrees are preserved verbatim.
func stripServedHTMLI18nAttrs(src []byte, zhMap map[string]string) []byte {
	if len(src) == 0 || len(zhMap) == 0 {
		return src
	}
	n := len(src)
	out := make([]byte, 0, n)

	isSpace := func(b byte) bool {
		return b == ' ' || b == '\t' || b == '\n' || b == '\r' || b == '\f'
	}
	isNameChar := func(b byte) bool {
		return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '_' || b == ':'
	}
	matchTagName := func(pos int, tag string) bool {
		if pos+len(tag) > n {
			return false
		}
		for k := 0; k < len(tag); k++ {
			b := src[pos+k]
			if b >= 'A' && b <= 'Z' {
				b += 'a' - 'A'
			}
			if b != tag[k] {
				return false
			}
		}
		if pos+len(tag) == n {
			return true
		}
		sep := src[pos+len(tag)]
		return sep == '>' || isSpace(sep) || sep == '/'
	}

	type htmlAttr struct {
		wsStart int // start of preceding whitespace (for clean removal)
		end     int // exclusive end of attribute
		name    []byte
		val     []byte
		quoted  bool
	}

	rawTag := ""
	tplDepth := 0
	noscriptDepth := 0
	i := 0
	for i < n {
		if rawTag != "" {
			if src[i] == '<' && i+2 < n && src[i+1] == '/' && matchTagName(i+2, rawTag) {
				start := i
				for i < n && src[i] != '>' {
					i++
				}
				if i < n {
					i++
				}
				out = append(out, src[start:i]...)
				rawTag = ""
				continue
			}
			out = append(out, src[i])
			i++
			continue
		}

		if src[i] != '<' {
			out = append(out, src[i])
			i++
			continue
		}

		// Preserve HTML comments verbatim.
		if i+4 <= n && src[i+1] == '!' && src[i+2] == '-' && src[i+3] == '-' {
			end := bytes.Index(src[i+4:], []byte("-->"))
			if end >= 0 {
				next := i + 4 + end + 3
				out = append(out, src[i:next]...)
				i = next
				continue
			}
			out = append(out, src[i:]...)
			break
		}

		// Closing tag: track </template> and </noscript> depth and copy verbatim.
		if i+1 < n && src[i+1] == '/' {
			if tplDepth > 0 && matchTagName(i+2, "template") {
				tplDepth--
			} else if noscriptDepth > 0 && matchTagName(i+2, "noscript") {
				noscriptDepth--
			}
			start := i
			for i < n && src[i] != '>' {
				i++
			}
			if i < n {
				i++
			}
			out = append(out, src[start:i]...)
			continue
		}

		// Non-element markup (<!DOCTYPE ...>, <?...>, stray '<').
		if i+1 >= n || !((src[i+1] >= 'a' && src[i+1] <= 'z') || (src[i+1] >= 'A' && src[i+1] <= 'Z')) {
			out = append(out, src[i])
			i++
			continue
		}

		tagStart := i
		p := i + 1
		for p < n && isNameChar(src[p]) {
			p++
		}
		tagName := src[tagStart+1 : p]

		// Parse attributes until unquoted '>'.
		var attrs []htmlAttr
		var textKey, titleKey, ariaKey, phKey string
		validTag := false
		selfClosing := false
		for p < n {
			wsStart := p
			for p < n && isSpace(src[p]) {
				p++
			}
			if p >= n {
				break
			}
			if src[p] == '>' {
				validTag = true
				p++
				break
			}
			if src[p] == '/' && p+1 < n && src[p+1] == '>' {
				selfClosing = true
				validTag = true
				p += 2
				break
			}
			nameStart := p
			for p < n && !isSpace(src[p]) && src[p] != '=' && src[p] != '>' && src[p] != '/' {
				p++
			}
			if p == nameStart {
				p++
				continue
			}
			name := src[nameStart:p]
			q := p
			for q < n && isSpace(src[q]) {
				q++
			}
			var val []byte
			quoted := false
			if q < n && src[q] == '=' {
				q++
				for q < n && isSpace(src[q]) {
					q++
				}
				if q < n && (src[q] == '"' || src[q] == '\'') {
					quote := src[q]
					q++
					vStart := q
					for q < n && src[q] != quote {
						q++
					}
					val = src[vStart:q]
					if q < n {
						q++
					}
					quoted = true
				} else {
					vStart := q
					for q < n && !isSpace(src[q]) && src[q] != '>' {
						q++
					}
					val = src[vStart:q]
				}
				p = q
			}
			attrs = append(attrs, htmlAttr{wsStart: wsStart, end: p, name: name, val: val, quoted: quoted})
			if quoted && len(val) > 0 {
				if bytes.EqualFold(name, []byte("data-i18n")) {
					textKey = string(val)
				} else if bytes.EqualFold(name, []byte("data-i18n-title")) {
					titleKey = string(val)
				} else if bytes.EqualFold(name, []byte("data-i18n-aria")) {
					ariaKey = string(val)
				} else if bytes.EqualFold(name, []byte("data-i18n-placeholder")) {
					phKey = string(val)
				}
			}
		}

		if !validTag {
			out = append(out, src[tagStart:]...)
			break
		}

		tagEnd := p
		isTemplate := bytes.EqualFold(tagName, []byte("template"))
		isNoscript := bytes.EqualFold(tagName, []byte("noscript"))
		if isTemplate && !selfClosing {
			tplDepth++
		} else if isNoscript && !selfClosing {
			noscriptDepth++
		}

		eligible := func(key string) (string, bool) {
			if key == "" {
				return "", false
			}
			want, ok := zhMap[key]
			if !ok || want == "" || bytes.IndexByte([]byte(want), '\\') >= 0 {
				return "", false
			}
			return want, true
		}

		if tplDepth == 0 && !isTemplate && noscriptDepth == 0 && !isNoscript && (titleKey != "" || ariaKey != "" || phKey != "") {
			wantTitle, okTitle := eligible(titleKey)
			wantAria, okAria := eligible(ariaKey)
			wantPh, okPh := eligible(phKey)
			if okTitle || okAria || okPh {
				cursor := tagStart
				for _, a := range attrs {
					drop := false
					if a.quoted && bytes.IndexByte(a.val, '&') < 0 {
						if okTitle && bytes.EqualFold(a.name, []byte("title")) && string(a.val) == wantTitle {
							drop = true
						} else if okAria && bytes.EqualFold(a.name, []byte("aria-label")) && string(a.val) == wantAria {
							drop = true
						} else if okPh && bytes.EqualFold(a.name, []byte("placeholder")) && string(a.val) == wantPh {
							drop = true
						}
					}
					if drop {
						out = append(out, src[cursor:a.wsStart]...)
						cursor = a.end
					}
				}
				out = append(out, src[cursor:tagEnd]...)
			} else {
				out = append(out, src[tagStart:tagEnd]...)
			}
		} else {
			out = append(out, src[tagStart:tagEnd]...)
		}

		if !selfClosing {
			for _, rt := range []string{"script", "style", "pre", "textarea"} {
				if bytes.EqualFold(tagName, []byte(rt)) {
					rawTag = rt
					break
				}
			}
		}
		if rawTag == "" && !selfClosing && tplDepth == 0 && !isTemplate && noscriptDepth == 0 && !isNoscript && !bytes.EqualFold(tagName, []byte("title")) && textKey != "" {
			if wantText, okText := eligible(textKey); okText {
				closePos := bytes.IndexByte(src[tagEnd:], '<')
				if closePos > 0 {
					absClose := tagEnd + closePos
					inner := src[tagEnd:absClose]
					if bytes.IndexByte(inner, '&') < 0 && string(inner) == wantText && absClose+2+len(tagName) < n && src[absClose+1] == '/' && bytes.EqualFold(src[absClose+2:absClose+2+len(tagName)], tagName) {
						q := absClose + 2 + len(tagName)
						for q < n && isSpace(src[q]) {
							q++
						}
						if q < n && src[q] == '>' {
							i = absClose
							continue
						}
					}
				}
			}
		}
		i = tagEnd
	}
	return out
}
