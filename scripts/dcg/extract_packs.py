"""Extract DCG rule packs from the Rust sources (static parsing, nothing executed).

Usage: python -I extract_packs.py <dcg-repo-root> <out.json>
"""
import json
import os
import sys

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from rustlex import lex, tree, strip_cfg_test, split_commas, is_p, is_id, is_g  # noqa: E402

ROOT = sys.argv[1]
OUT = sys.argv[2]
SRC = os.path.join(ROOT, 'src')

BUILTIN_MACROS = {'vec', 'concat', 'format', 'matches', 'assert', 'assert_eq', 'debug_assert',
                  'panic', 'println', 'eprintln', 'write', 'writeln', 'unreachable', 'cfg',
                  'stringify', 'include_str', 'safe_pattern', 'destructive_pattern', 'todo',
                  'debug_assert_eq', 'assert_ne', 'macro_rules'}


class Problem(Exception):
    pass


def module_of(path):
    rel = os.path.relpath(path, SRC).replace('\\', '/')
    parts = rel[:-3].split('/')
    if parts[-1] in ('mod', 'lib', 'main'):
        parts = parts[:-1]
    return tuple(parts)


class Crate:
    def __init__(self):
        self.files = {}       # module tuple -> file path
        self.fns = {}         # name -> list of (mod, body_children, line)
        self.consts = {}      # name -> list of (mod, expr_tokens, line)
        self.macros = {}      # name -> list of (mod, rules)
        self.trees = {}
        for dp, _, fns in os.walk(SRC):
            for f in fns:
                if f.endswith('.rs'):
                    p = os.path.join(dp, f)
                    with open(p, encoding='utf-8') as fh:
                        src = fh.read()
                    mod = module_of(p)
                    try:
                        t = strip_cfg_test(tree(lex(src)))
                    except Exception as e:  # pragma: no cover
                        print('LEX FAIL', p, e, file=sys.stderr)
                        continue
                    self.files[mod] = p
                    self.trees[mod] = t
                    self.index(mod, t)

    def index(self, mod, items):
        n = len(items)
        i = 0
        while i < n:
            t = items[i]
            if is_id(t, 'fn') and i + 1 < n and is_id(items[i + 1]):
                name = items[i + 1][1]
                j = i + 2
                while j < n and not is_g(items[j], '('):
                    j += 1
                j += 1
                while j < n and not is_g(items[j], '{') and not is_p(items[j], ';'):
                    j += 1
                if j < n and is_g(items[j], '{'):
                    self.fns.setdefault(name, []).append((mod, items[j][2], t[2]))
            elif (is_id(t, 'const') or is_id(t, 'static')) and i + 1 < n and is_id(items[i + 1]) \
                    and items[i + 1][1] not in ('fn', 'mut'):
                name = items[i + 1][1]
                j = i + 2
                while j < n and not is_p(items[j], '=') and not is_p(items[j], ';'):
                    j += 1
                if j < n and is_p(items[j], '='):
                    k = j + 1
                    while k < n and not is_p(items[k], ';'):
                        k += 1
                    self.consts.setdefault(name, []).append((mod, items[j + 1:k], t[2]))
            elif is_id(t, 'macro_rules') and i + 3 < n and is_p(items[i + 1], '!') and is_id(items[i + 2]) \
                    and is_g(items[i + 3]):
                name = items[i + 2][1]
                body = items[i + 3][2]
                rules = []
                k = 0
                while k < len(body):
                    if is_g(body[k]) and k + 2 < len(body) and is_p(body[k + 1], '=>'):
                        rules.append((body[k][2], body[k + 2][2]))
                        k += 3
                    else:
                        k += 1
                self.macros.setdefault(name, []).append((mod, rules))
            if is_g(t):
                self.index(mod, t[2])
            i += 1

    # ---- resolution -------------------------------------------------------
    def resolve_mod(self, path, cur):
        """path: list of segments before the item name."""
        if not path:
            return None
        segs = list(path)
        if segs[0] in ('crate', '$crate'):
            base = ()
            segs = segs[1:]
        elif segs[0] == 'super':
            base = cur[:-1]
            segs = segs[1:]
            while segs and segs[0] == 'super':
                base = base[:-1]
                segs = segs[1:]
        elif segs[0] == 'self':
            base = cur
            segs = segs[1:]
        else:
            base = cur
        return tuple(base) + tuple(segs)

    def lookup(self, table, name, path, cur):
        cands = table.get(name, [])
        if not cands:
            return None
        if path:
            m = self.resolve_mod(path, cur)
            for c in cands:
                if c[0] == m:
                    return c
            # try relative to crate root as well
            m2 = self.resolve_mod(['crate'] + list(path), cur)
            for c in cands:
                if c[0] == m2:
                    return c
        for c in cands:
            if c[0] == cur:
                return c
        # parent / sibling modules
        for c in cands:
            if c[0][:-1] == cur[:-1] or c[0] == cur[:-1]:
                return c
        for c in cands:
            if c[0][:len(cur) - 1] == cur[:-1]:
                return c
        if len(cands) == 1:
            return cands[0]
        return None

    # ---- macros -----------------------------------------------------------
    def expand(self, name, args, cur):
        m = self.lookup(self.macros, name, None, cur)
        if not m:
            raise Problem(f'unknown macro {name}! in {cur}')
        _, rules = m
        argparts = split_commas(args)
        for matcher, trans in rules:
            mparts = split_commas(matcher)
            # drop trailing optional comma repetition `$(,)?`
            if mparts and len(mparts[-1]) >= 2 and is_p(mparts[-1][0], '$') and is_g(mparts[-1][1], '('):
                if not mparts[-1][1][2]:
                    mparts = mparts[:-1]
            if mparts and len(mparts[-1]) == 3 and is_p(mparts[-1][0], '$') and is_g(mparts[-1][1], '(') \
                    and mparts[-1][1][2] == [] :
                mparts = mparts[:-1]
            if len(mparts) != len(argparts):
                continue
            binds = {}
            ok = True
            for mp, ap in zip(mparts, argparts):
                if len(mp) == 4 and is_p(mp[0], '$') and is_id(mp[1]) and is_p(mp[2], ':') and is_id(mp[3]):
                    frag = mp[3][1]
                    if frag == 'literal' and not (len(ap) == 1 and ap[0][0] in ('str', 'num', 'char')):
                        ok = False
                        break
                    if frag == 'ident' and not (len(ap) == 1 and is_id(ap[0])):
                        ok = False
                        break
                    binds[mp[1][1]] = ap
                else:
                    if [x[:2] for x in mp] != [x[:2] for x in ap]:
                        ok = False
                        break
            if not ok:
                continue
            return self.transcribe(trans, binds)
        raise Problem(f'no rule of {name}! matched in {cur}')

    def transcribe(self, toks, binds):
        out = []
        i = 0
        while i < len(toks):
            t = toks[i]
            if is_p(t, '$') and i + 1 < len(toks) and is_id(toks[i + 1]):
                nm = toks[i + 1][1]
                if nm == 'crate':
                    out.append(('ident', 'crate', t[2]))
                elif nm in binds:
                    out.extend(binds[nm])
                else:
                    raise Problem(f'unbound ${nm}')
                i += 2
                continue
            if is_p(t, '$'):
                raise Problem('macro repetition in transcriber not supported')
            if is_g(t):
                out.append(('group', t[1], self.transcribe(t[2], binds), t[3]))
            else:
                out.append(t)
            i += 1
        # a transcriber body `{ expr }` used in expression position
        return out

    # ---- expression evaluation -------------------------------------------
    def strip_expr(self, toks):
        toks = list(toks)
        while toks and is_p(toks[-1], ','):
            toks = toks[:-1]
        while toks and (is_p(toks[0], '&') or is_id(toks[0], 'mut')):
            toks = toks[1:]
        if len(toks) == 2 and is_id(toks[0], 'const') and is_g(toks[1], '{'):
            return self.strip_expr(toks[1][2])
        # strip trailing .to_string() / .into() / .as_str()
        while len(toks) >= 3 and is_p(toks[-3], '.') and is_id(toks[-2]) and is_g(toks[-1], '(') \
                and toks[-2][1] in ('to_string', 'into', 'as_str', 'to_owned') and not toks[-1][2]:
            toks = toks[:-3]
        # a single block group `{ ... }` (macro transcriber)
        if len(toks) == 1 and is_g(toks[0], '{'):
            return self.strip_expr(toks[0][2])
        if len(toks) == 1 and is_g(toks[0], '(') :
            return self.strip_expr(toks[0][2])
        return toks

    def split_path(self, toks):
        """Return (segments, rest) where toks start with a path a::b::c."""
        segs = []
        i = 0
        if i < len(toks) and is_p(toks[i], '$') and i + 1 < len(toks) and is_id(toks[i + 1], 'crate'):
            segs.append('crate')
            i += 2
            if i < len(toks) and is_p(toks[i], '::'):
                i += 1
        while i < len(toks) and is_id(toks[i]):
            segs.append(toks[i][1])
            i += 1
            if i < len(toks) and is_p(toks[i], '::'):
                i += 1
            else:
                break
        return segs, toks[i:]

    def eval_str(self, toks, cur, depth=0):
        if depth > 60:
            raise Problem('recursion')
        toks = self.strip_expr(toks)
        if len(toks) == 1 and toks[0][0] == 'str':
            return toks[0][1]
        if len(toks) == 1 and toks[0][0] == 'char':
            return toks[0][1]
        segs, rest = self.split_path(toks)
        if segs and len(rest) == 2 and is_p(rest[0], '!') and is_g(rest[1]):
            name = segs[-1]
            if name == 'concat':
                return ''.join(self.eval_str(p, cur, depth + 1) for p in split_commas(rest[1][2]))
            exp = self.expand(name, rest[1][2], self.lookup(self.macros, name, None, cur)[0])
            mm = self.lookup(self.macros, name, None, cur)[0]
            return self.eval_str(exp, mm if mm else cur, depth + 1)
        if segs and len(rest) == 1 and is_g(rest[0], '('):
            name = segs[-1]
            if name in ('new', 'Some'):
                return self.eval_str(rest[0][2], cur, depth + 1)
            raise Problem(f'call {"::".join(segs)}() in string position')
        if segs and not rest:
            c = self.lookup(self.consts, segs[-1], segs[:-1], cur)
            if not c:
                raise Problem(f'unknown const {"::".join(segs)} in {cur}')
            return self.eval_str(c[1], c[0], depth + 1)
        raise Problem(f'cannot evaluate string expr: {toks[:6]}')

    def eval_opt_str(self, toks, cur):
        toks = self.strip_expr(toks)
        if len(toks) == 1 and is_id(toks[0], 'None'):
            return None
        return self.eval_str(toks, cur)

    def eval_list(self, toks, cur, depth=0):
        toks = self.strip_expr(toks)
        if len(toks) == 1 and is_g(toks[0], '['):
            return [self.eval_str(p, cur) for p in split_commas(toks[0][2])]
        segs, rest = self.split_path(toks)
        if segs and not rest:
            c = self.lookup(self.consts, segs[-1], segs[:-1], cur)
            if not c:
                raise Problem(f'unknown list const {segs}')
            return self.eval_list(c[1], c[0], depth + 1)
        raise Problem(f'cannot eval list {toks[:5]}')

    def eval_suggestions(self, toks, cur):
        toks = self.strip_expr(toks)
        segs, rest = self.split_path(toks)
        if segs and not rest:
            c = self.lookup(self.consts, segs[-1], segs[:-1], cur)
            if not c:
                raise Problem(f'unknown suggestions const {segs}')
            return self.eval_suggestions(c[1], c[0])
        if len(toks) == 1 and is_g(toks[0], '['):
            out = []
            for p in split_commas(toks[0][2]):
                s, r = self.split_path(p)
                if not s or len(r) != 1 or not is_g(r[0], '('):
                    raise Problem(f'bad suggestion {p[:4]}')
                kind = s[-1]
                args = split_commas(r[0][2])
                d = {'command': self.eval_str(args[0], cur), 'description': self.eval_str(args[1], cur)}
                if kind == 'with_platform':
                    d['platform'] = self.split_path(args[2])[0][-1].lower()
                if kind == 'gated':
                    d['gated'] = True
                out.append(d)
            return out
        raise Problem(f'cannot eval suggestions {toks[:4]}')

    # ---- pattern collection ----------------------------------------------
    def parse_safe_macro(self, args, cur, line):
        parts = split_commas(args)
        if len(parts) != 2:
            raise Problem('safe_pattern! arity')
        return {'name': self.eval_str(parts[0], cur), 'regex': self.eval_str(parts[1], cur),
                '_src': f'{self.rel(cur)}:{line}'}

    def parse_destr_macro(self, args, cur, line):
        parts = split_commas(args)
        exe = None
        if parts and is_id(parts[-1][0], 'executables') and is_p(parts[-1][1], '='):
            exe = self.eval_list(parts[-1][2:], cur)
            parts = parts[:-1]
        d = {}
        if len(parts) == 2:
            d['name'] = None
            d['regex'] = self.eval_str(parts[0], cur)
            d['reason'] = self.eval_str(parts[1], cur)
        else:
            d['name'] = self.eval_str(parts[0], cur)
            d['regex'] = self.eval_str(parts[1], cur)
            d['reason'] = self.eval_str(parts[2], cur)
        d['severity'] = 'high'
        if len(parts) >= 4:
            d['severity'] = self.split_path(parts[3])[0][-1].lower()
        if len(parts) >= 5:
            d['explanation'] = self.eval_str(parts[4], cur)
        if len(parts) >= 6:
            d['suggestions'] = self.eval_suggestions(parts[5], cur)
        if exe is not None:
            d['executables'] = exe
        d['_src'] = f'{self.rel(cur)}:{line}'
        return d

    def parse_struct(self, kind, fields_children, cur, line):
        fields = {}
        for p in split_commas(fields_children):
            if len(p) >= 2 and is_id(p[0]) and is_p(p[1], ':'):
                fields[p[0][1]] = p[2:]
        if kind == 'SafePattern':
            return {'name': self.eval_str(fields['name'], cur), 'regex': self.eval_regex_field(fields['regex'], cur),
                    '_src': f'{self.rel(cur)}:{line}'}
        d = {'name': self.eval_opt_str(fields['name'], cur), 'regex': self.eval_regex_field(fields['regex'], cur),
             'reason': self.eval_str(fields['reason'], cur)}
        d['severity'] = self.split_path(fields['severity'])[0][-1].lower() if 'severity' in fields else 'high'
        if 'explanation' in fields:
            e = self.eval_opt_str(fields['explanation'], cur)
            if e is not None:
                d['explanation'] = e
        if 'suggestions' in fields:
            s = self.strip_expr(fields['suggestions'])
            if not (len(s) == 1 and is_g(s[0], '[') and not s[0][2]):
                d['suggestions'] = self.eval_suggestions(fields['suggestions'], cur)
        if 'executables' in fields:
            ex = self.strip_expr(fields['executables'])
            if not (len(ex) == 1 and is_id(ex[0], 'None')):
                if is_id(ex[0], 'Some') and len(ex) == 2 and is_g(ex[1], '('):
                    ex = ex[1][2]
                d['executables'] = self.eval_list(ex, cur)
        d['_src'] = f'{self.rel(cur)}:{line}'
        return d

    def eval_regex_field(self, toks, cur):
        toks = self.strip_expr(toks)
        segs, rest = self.split_path(toks)
        if segs and segs[-1] == 'new' and len(rest) == 1 and is_g(rest[0], '('):
            return self.eval_str(rest[0][2], cur)
        if segs and not rest:
            c = self.lookup(self.consts, segs[-1], segs[:-1], cur)
            if c:
                return self.eval_regex_field(c[1], c[0])
        return self.eval_str(toks, cur)

    def rel(self, mod):
        return os.path.relpath(self.files[mod], ROOT).replace('\\', '/')

    def collect(self, toks, cur, kind, stack, out):
        """kind: 'safe' or 'destructive'. Walk tokens in order."""
        n = len(toks)
        i = 0
        while i < n:
            t = toks[i]
            # path prefix
            if is_id(t) or (is_p(t, '$') and i + 1 < n and is_id(toks[i + 1], 'crate')):
                segs, rest = self.split_path(toks[i:])
                consumed = n - i - len(rest)
                name = segs[-1] if segs else None
                prev_dot = i > 0 and is_p(toks[i - 1], '.')
                nxt = rest[0] if rest else None
                nxt2 = rest[1] if len(rest) > 1 else None
                if name and is_p(nxt, '!') and is_g(nxt2):
                    line = nxt2[3]
                    if name == 'safe_pattern':
                        if kind == 'safe':
                            out.append(self.parse_safe_macro(nxt2[2], cur, line))
                    elif name == 'destructive_pattern':
                        if kind == 'destructive':
                            out.append(self.parse_destr_macro(nxt2[2], cur, line))
                    elif name in BUILTIN_MACROS:
                        self.collect(nxt2[2], cur, kind, stack, out)
                    else:
                        m = self.lookup(self.macros, name, None, cur)
                        if m:
                            exp = self.expand(name, nxt2[2], m[0])
                            # expansion lines refer to the macro def; keep caller's line
                            before = len(out)
                            self.collect(exp, cur, kind, stack, out)
                            for d in out[before:]:
                                d['_src'] = f'{self.rel(cur)}:{line}'
                    i += consumed + 2
                    continue
                if name in ('SafePattern', 'DestructivePattern') and is_g(nxt, '{'):
                    if (name == 'SafePattern') == (kind == 'safe'):
                        out.append(self.parse_struct(name, nxt[2], cur, nxt[3]))
                    i += consumed + 1
                    continue
                if name and is_g(nxt, '(') and not prev_dot:
                    f = self.lookup(self.fns, name, segs[:-1], cur)
                    if f and (f[0], name) not in stack:
                        self.collect(f[1], f[0], kind, stack + [(f[0], name)], out)
                    self.collect(nxt[2], cur, kind, stack, out)
                    i += consumed + 1
                    continue
                i += max(consumed, 1)
                continue
            if is_g(t):
                self.collect(t[2], cur, kind, stack, out)
            i += 1


def find_pack_literal(c, toks, cur):
    for i, t in enumerate(toks):
        if is_id(t, 'Pack') and i + 1 < len(toks) and is_g(toks[i + 1], '{'):
            return toks[i + 1][2]
        if is_g(t):
            r = find_pack_literal(c, t[2], cur)
            if r is not None:
                return r
    return None


def main():
    c = Crate()
    packs_mod = ('packs',)
    entries_tok = c.lookup(c.consts, 'PACK_ENTRIES', None, packs_mod)
    expr = c.strip_expr(entries_tok[1])
    entries = []
    for part in split_commas(expr[0][2]):
        segs, rest = c.split_path(part)
        args = split_commas(rest[0][2])
        pid = c.eval_str(args[0], packs_mod)
        kws = c.eval_list(args[1], packs_mod)
        bsegs, _ = c.split_path(args[2])
        entries.append((pid, kws, bsegs, part[0][2]))
    presets = {}
    pm = c.lookup(c.consts, 'CAREFUL_COMPANY_PRESET_MEMBERS', None, packs_mod)
    if pm:
        presets['careful_company_running_windows'] = c.eval_list(pm[1], pm[0])

    default_on = lambda pid: pid.startswith('core.') or pid == 'system.disk'  # noqa: E731
    windows_default = {'windows.filesystem', 'windows.system'}

    packs = []
    problems = []
    for pid, kws, bsegs, line in entries:
        f = c.lookup(c.fns, bsegs[-1], bsegs[:-1], packs_mod)
        if not f:
            problems.append(f'{pid}: builder {bsegs} not found')
            continue
        fmod, body, fline = f
        lit = find_pack_literal(c, body, fmod)
        rec = {'id': pid, 'category': pid.split('.')[0]}
        if lit is None:
            problems.append(f'{pid}: no Pack literal')
            continue
        fields = {}
        for p in split_commas(lit):
            if len(p) >= 2 and is_id(p[0]) and is_p(p[1], ':'):
                fields[p[0][1]] = p[2:]
        try:
            lit_id = c.eval_str(fields['id'], fmod)
            if lit_id != pid:
                problems.append(f'{pid}: Pack literal id is {lit_id}')
            rec['name'] = c.eval_str(fields['name'], fmod)
            rec['description'] = c.eval_str(fields['description'], fmod)
            rec['source_file'] = c.rel(fmod)
            rec['enabled_by_default'] = default_on(pid)
            if pid in windows_default:
                rec['enabled_by_default_condition'] = (
                    'on when dcg runs on Windows, or for a PowerShell/cmd hook payload on any host')
            rec['keywords'] = kws
            pack_kws = c.eval_list(fields['keywords'], fmod)
            if sorted(set(pack_kws)) != sorted(set(kws)):
                rec['pack_struct_keywords'] = pack_kws
        except Problem as e:
            problems.append(f'{pid}: {e}')
            continue
        for kind, field in (('safe', 'safe_patterns'), ('destructive', 'destructive_patterns')):
            out = []
            try:
                c.collect(fields[field], fmod, kind, [(fmod, 'create_pack')], out)
            except Problem as e:
                problems.append(f'{pid} {field}: {e}')
            for d in out:
                if d.get('regex') == '(?!)':
                    d['semantic_only'] = True
            rec[field] = out
        packs.append(rec)
    result = {'source': 'Destructive Command Guard (dcg), extracted statically from src/packs',
              'enabled_by_default_rule': 'src/config.rs:2199-2246 (PacksConfig::requested_pack_ids / resolve_requested_pack_ids): core (all core.* packs, cannot be disabled) and system.disk always; windows.filesystem and windows.system when cfg!(windows) or the payload is PowerShell/cmd. Everything else is opt-in via [packs] enabled.',
              'presets': presets,
              'packs': packs}
    with open(OUT, 'w', encoding='utf-8') as fh:
        json.dump(result, fh, indent=1, ensure_ascii=False)
    for p in problems:
        print('PROBLEM', p)
    print('packs', len(packs), 'safe', sum(len(p['safe_patterns']) for p in packs),
          'destructive', sum(len(p['destructive_patterns']) for p in packs))


if __name__ == '__main__':
    main()
