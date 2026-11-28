"""Minimal Rust lexer + token-tree builder, enough to read DCG pack sources.

Tokens are tuples:
  ('ident', name, line)
  ('str', value, line)        string literal with escapes / raw-ness resolved
  ('char', value, line)
  ('lifetime', name, line)
  ('num', text, line)
  ('punct', text, line)
  ('group', delim, children, line)   delim in '(', '[', '{'
"""
import re

_IDENT = re.compile(r'[A-Za-z_][A-Za-z0-9_]*')
_NUM = re.compile(r'[0-9][0-9A-Za-z_\.]*')


def _unescape(body, line):
    out = []
    i = 0
    n = len(body)
    while i < n:
        c = body[i]
        if c != '\\':
            out.append(c)
            i += 1
            continue
        i += 1
        e = body[i]
        if e == 'n':
            out.append('\n'); i += 1
        elif e == 'r':
            out.append('\r'); i += 1
        elif e == 't':
            out.append('\t'); i += 1
        elif e == '\\':
            out.append('\\'); i += 1
        elif e == '0':
            out.append('\0'); i += 1
        elif e == "'":
            out.append("'"); i += 1
        elif e == '"':
            out.append('"'); i += 1
        elif e == 'x':
            out.append(chr(int(body[i + 1:i + 3], 16))); i += 3
        elif e == 'u':
            j = body.index('}', i)
            out.append(chr(int(body[i + 2:j], 16))); i = j + 1
        elif e == '\n' or e == '\r':
            # line continuation: skip newline and following whitespace
            while i < n and body[i] in ' \t\r\n':
                i += 1
        else:
            raise ValueError(f'bad escape \\{e} at line {line}')
    return ''.join(out)


def lex(src):
    toks = []
    i = 0
    n = len(src)
    line = 1
    while i < n:
        c = src[i]
        if c == '\n':
            line += 1; i += 1; continue
        if c in ' \t\r':
            i += 1; continue
        if src.startswith('//', i):
            j = src.find('\n', i)
            i = n if j < 0 else j
            continue
        if src.startswith('/*', i):
            depth = 0
            while i < n:
                if src.startswith('/*', i):
                    depth += 1; i += 2
                elif src.startswith('*/', i):
                    depth -= 1; i += 2
                    if depth == 0:
                        break
                else:
                    if src[i] == '\n':
                        line += 1
                    i += 1
            continue
        # raw strings: r"..", r#".."#, br"..", cr".."
        m = re.match(r'(?:b|c)?r(#*)"', src[i:i + 40])
        if m:
            hashes = m.group(1)
            start = i + m.end()
            end_tok = '"' + hashes
            j = src.index(end_tok, start)
            val = src[start:j]
            toks.append(('str', val, line))
            line += val.count('\n')
            i = j + len(end_tok)
            continue
        if c == '"' or (c in 'bc' and i + 1 < n and src[i + 1] == '"'):
            start = i + (1 if c == '"' else 2)
            j = start
            while src[j] != '"':
                if src[j] == '\\':
                    j += 2
                else:
                    j += 1
            body = src[start:j]
            toks.append(('str', _unescape(body, line), line))
            line += body.count('\n')
            i = j + 1
            continue
        if c == "'" or (c == 'b' and i + 1 < n and src[i + 1] == "'"):
            k = i + (1 if c == "'" else 2)
            if src[k] == '\\':
                j = k + 2
                while src[j] != "'":
                    j += 1
                toks.append(('char', _unescape(src[k:j], line), line))
                i = j + 1
                continue
            if k + 1 < n and src[k + 1] == "'":
                toks.append(('char', src[k], line))
                i = k + 2
                continue
            m = _IDENT.match(src, k)
            toks.append(('lifetime', m.group(0), line))
            i = m.end()
            continue
        if src.startswith('r#', i) and _IDENT.match(src, i + 2):
            m = _IDENT.match(src, i + 2)
            toks.append(('ident', m.group(0), line))
            i = m.end()
            continue
        m = _IDENT.match(src, i)
        if m:
            toks.append(('ident', m.group(0), line))
            i = m.end()
            continue
        m = _NUM.match(src, i)
        if m:
            toks.append(('num', m.group(0), line))
            i = m.end()
            continue
        for p in ('::', '=>', '->', '..'):
            if src.startswith(p, i):
                toks.append(('punct', p, line)); i += len(p)
                break
        else:
            toks.append(('punct', c, line)); i += 1
    return toks


_CLOSE = {'(': ')', '[': ']', '{': '}'}


def tree(toks):
    stack = [[]]
    opens = []
    for t in toks:
        if t[0] == 'punct' and t[1] in _CLOSE:
            opens.append(t)
            stack.append([])
        elif t[0] == 'punct' and t[1] in (')', ']', '}'):
            o = opens.pop()
            assert _CLOSE[o[1]] == t[1], (o, t)
            children = stack.pop()
            stack[-1].append(('group', o[1], children, o[2]))
        else:
            stack[-1].append(t)
    assert len(stack) == 1, 'unbalanced'
    return stack[0]


def is_p(t, s):
    return t is not None and t[0] == 'punct' and t[1] == s


def is_id(t, s=None):
    return t is not None and t[0] == 'ident' and (s is None or t[1] == s)


def is_g(t, d=None):
    return t is not None and t[0] == 'group' and (d is None or t[1] == d)


def _is_cfg_test(attr_children):
    # attr_children: contents of #[ ... ]
    if len(attr_children) == 2 and is_id(attr_children[0], 'cfg') and is_g(attr_children[1], '('):
        inner = attr_children[1][2]
        return len(inner) == 1 and is_id(inner[0], 'test')
    if len(attr_children) == 1 and is_id(attr_children[0], 'test'):
        return True
    return False


def strip_cfg_test(items):
    """Remove items annotated #[cfg(test)] or #[test], recursively."""
    out = []
    i = 0
    n = len(items)
    while i < n:
        t = items[i]
        if is_p(t, '#') and i + 1 < n and is_g(items[i + 1], '[') and _is_cfg_test(items[i + 1][2]):
            # skip the attribute and the item it annotates
            i += 2
            while i < n:
                u = items[i]
                i += 1
                if is_p(u, ';'):
                    break
                if is_g(u, '{'):
                    break
            continue
        if is_g(t):
            out.append(('group', t[1], strip_cfg_test(t[2]), t[3]))
        else:
            out.append(t)
        i += 1
    return out


def split_commas(children):
    parts = [[]]
    for t in children:
        if is_p(t, ','):
            parts.append([])
        else:
            parts[-1].append(t)
    if parts and parts[-1] == []:
        parts.pop()
    return parts
