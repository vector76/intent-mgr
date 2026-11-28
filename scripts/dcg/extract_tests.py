"""Extract command -> expected-outcome test cases from DCG's Rust tests and TOML corpus.

Usage: python -I extract_tests.py <dcg-repo-root> <packs.json> <out.json>

Sources:
  * src/packs/**.rs unit tests (pack-level helpers: Pack::check semantics)
  * tests/**.rs integration tests (helpers named for deny/allow; whole pipeline)
  * tests/corpus/**.toml (whole evaluator, corpus_config = defaults minus windows packs)
Only calls whose command argument is a string literal (or a for-loop over a
literal array) are taken.
"""
import json
import os
import re
import sys
import tomllib

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))
from rustlex import lex, tree, split_commas, is_p, is_id, is_g  # noqa: E402

ROOT, PACKS, OUT = sys.argv[1], sys.argv[2], sys.argv[3]
packs = json.load(open(PACKS, encoding='utf-8'))['packs']
FILE_PACK = {}
for p in packs:
    FILE_PACK.setdefault(p['source_file'], p['id'])

# helper name -> (expect, level, meaning of 2nd non-command literal)
PACK_HELPERS = {
    'assert_blocks': ('deny', 'pack', 'reason_contains'),
    'assert_blocks_with_pattern': ('deny', 'pack', 'rule'),
    'assert_blocks_with_severity': ('deny', 'pack', 'severity'),
    'assert_blocks_reachably': ('deny', 'pack', 'rule'),
    'assert_severity_reachably': ('deny', 'pack', 'severity'),
    'assert_allows': ('allow', 'pack', None),
    'assert_allows_reachably': ('allow', 'pack', None),
    'assert_safe_pattern_matches': ('allow', 'pack-safe-match', None),
    'assert_no_match': ('allow', 'pack-no-match', None),
    'test_batch_blocks': ('deny', 'pack', 'reason_contains'),
    'test_batch_allows': ('allow', 'pack', None),
    'assert_rm_parser_denies': ('deny', 'pack', 'rule'),
    'assert_rm_parser_allows': ('allow', 'pack', None),
}
# integration-level helpers (pipeline); matched by name
PIPE_DENY = re.compile(r'^(assert_(hook_)?(denied|denies|blocked|blocks)(_[a-z_]+)?|assert_default_blocked|assert_[a-z]+_denied|assert_denies_with_rule|check_blocked)$')
PIPE_ALLOW = re.compile(r'^(assert_(hook_)?(allowed|allows)(_[a-z_]+)?|assert_[a-z]+_allowed|assert_allows_command)$')
PRED_DENY = re.compile(r'^(is_denied|hook_denies|claude_hook_denies|is_blocked|denied|blocks|hook_denies_bash|is_hard_block)$')
PRED_ALLOW = re.compile(r'^(is_allowed|allowed|hook_allows)$')
RULE_ID = re.compile(r'^[a-z_][a-z0-9_]*(?:\.[a-z0-9_]+)?:[A-Za-z0-9_.-]+$')
PACK_ID = re.compile(r'^[a-z_][a-z0-9_]*\.[a-z0-9_]+$')

cases = []


def lit_value(toks, binds, consts):
    toks = list(toks)
    while toks and is_p(toks[0], '&'):
        toks = toks[1:]
    if len(toks) == 3 and is_id(toks[0], 'vec') and is_p(toks[1], '!') and is_g(toks[2], '['):
        toks = [toks[2]]
    if len(toks) == 1 and toks[0][0] == 'str':
        return toks[0][1]
    if len(toks) == 1 and is_id(toks[0]) and toks[0][1] in binds:
        return binds[toks[0][1]]
    if len(toks) == 1 and is_id(toks[0]) and toks[0][1] in consts:
        return consts[toks[0][1]]
    if len(toks) == 1 and is_g(toks[0], '['):
        vals = [lit_value(p, binds, consts) for p in split_commas(toks[0][2])]
        if vals and all(isinstance(v, (str, tuple)) for v in vals):
            return vals
    if len(toks) == 1 and is_g(toks[0], '('):
        vals = [lit_value(p, binds, consts) for p in split_commas(toks[0][2])]
        if vals and all(v is not None for v in vals):
            return tuple(vals)
    if len(toks) == 3 and is_id(toks[0], 'Severity') and is_p(toks[1], '::') and is_id(toks[2]):
        return ('severity', toks[2][1].lower())
    if len(toks) >= 3 and is_id(toks[-1]) and is_p(toks[-2], '::') and toks[-3][1] == 'Severity':
        return ('severity', toks[-1][1].lower())
    return None


def file_consts(items):
    """Top-level-ish `const NAME: ... = &[ "..", .. ];` string arrays/tuples."""
    out = {}

    def walk(ts):
        for i, t in enumerate(ts):
            if (is_id(t, 'const') or is_id(t, 'static')) and i + 1 < len(ts) and is_id(ts[i + 1]):
                j = i + 2
                while j < len(ts) and not is_p(ts[j], '=') and not is_p(ts[j], ';'):
                    j += 1
                if j < len(ts) and is_p(ts[j], '='):
                    k = j + 1
                    while k < len(ts) and not is_p(ts[k], ';'):
                        k += 1
                    v = lit_value(ts[j + 1:k], {}, out)
                    if v is not None:
                        out[ts[i + 1][1]] = v
            if is_g(t):
                walk(t[2])
    walk(items)
    return out


def iter_items(toks, consts):
    """Return a list of literal items for a for-loop iterator expression."""
    toks = [t for t in toks if not is_p(t, '&')]
    # strip .iter() / .into_iter() / .iter().copied()
    while len(toks) >= 3 and is_p(toks[-3], '.') and is_id(toks[-2]) and is_g(toks[-1], '(') \
            and toks[-2][1] in ('iter', 'into_iter', 'copied', 'cloned'):
        toks = toks[:-3]
    if len(toks) == 1 and is_g(toks[0], '['):
        vals = [lit_value(p, {}, consts) for p in split_commas(toks[0][2])]
        if vals and all(v is not None for v in vals):
            return vals
    if len(toks) == 1 and is_id(toks[0]) and toks[0][1] in consts and isinstance(consts[toks[0][1]], list):
        return consts[toks[0][1]]
    # const tuple arrays parsed as list of tuples
    if len(toks) == 1 and is_id(toks[0]) and toks[0][1] in consts:
        v = consts[toks[0][1]]
        if isinstance(v, list):
            return v
    return None


def bind_pattern(pat, value):
    pat = [t for t in pat if not is_p(t, '&')]
    if len(pat) == 1 and is_id(pat[0]):
        return {pat[0][1]: value}
    if len(pat) == 1 and is_g(pat[0], '(') and isinstance(value, tuple):
        names = split_commas(pat[0][2])
        if len(names) == len(value):
            out = {}
            for n, v in zip(names, value):
                n = [t for t in n if not is_p(t, '&')]
                if len(n) == 1 and is_id(n[0]):
                    out[n[0][1]] = v
            return out
    return None


def pack_of_arg(toks, packvars, default):
    flat = []

    def fl(ts):
        for t in ts:
            if is_g(t):
                fl(t[2])
            else:
                flat.append(t)
    fl(toks)
    names = [t[1] for t in flat if is_id(t)]
    for n in names:
        if n in packvars:
            return packvars[n]
    if 'create_pack' in names:
        idx = names.index('create_pack')
        segs = names[:idx]
        return ('mod', segs)
    return default


def resolve_mod_pack(rel, segs):
    """rel: file path relative to repo; segs: module path segments to a create_pack."""
    segs = [s for s in segs if s not in ('crate', 'self')]
    if segs[:1] == ['packs']:
        cand = 'src/' + '/'.join(segs)
    elif segs[:1] == ['super']:
        base = os.path.dirname(rel)
        if os.path.basename(rel) != 'mod.rs':
            base = os.path.dirname(rel) if False else base
        cand = base + '/' + '/'.join(segs[1:])
    else:
        base = os.path.dirname(rel)
        cand = base + '/' + '/'.join(segs) if segs else rel[:-3]
    for c in (cand + '.rs', cand + '/mod.rs'):
        if c in FILE_PACK:
            return FILE_PACK[c]
    return None


def add(command, expect, pack, rule, src, helper, level, extra=None):
    if not isinstance(command, str):
        return
    d = {'command': command, 'expect': expect, 'pack': pack, 'rule': rule, 'source': src,
         'helper': helper, 'level': level}
    if extra:
        d.update(extra)
    cases.append(d)


def handle_call(name, args, line, rel, binds, consts, packvars, filepack, negated=False, pred=False, stmt=False):
    argv = split_commas(args)
    vals = [lit_value(a, binds, consts) for a in argv]
    src = f'{rel}:{line}'
    if name in PACK_HELPERS and rel.startswith('src/'):
        expect, level, second = PACK_HELPERS[name]
        if len(argv) < 2:
            return
        pk = pack_of_arg(argv[0], packvars, filepack)
        if isinstance(pk, tuple):
            pk = resolve_mod_pack(rel, pk[1])
        cmd = vals[1]
        if isinstance(cmd, list) and not all(isinstance(x, str) for x in cmd):
            return
        extra = {}
        rule = None
        if second and len(vals) > 2 and vals[2] is not None:
            v = vals[2]
            if second == 'rule':
                rule = v
            elif second == 'severity' and isinstance(v, tuple):
                extra['severity'] = v[1]
            elif second == 'reason_contains':
                extra['reason_contains'] = v
            if name == 'assert_rm_parser_denies' and len(vals) > 3 and isinstance(vals[3], tuple):
                extra['severity'] = vals[3][1]
        cmds = cmd if isinstance(cmd, list) else [cmd]
        for c in cmds:
            add(c, expect, pk, rule, src, name, level, extra)
        return
    if not rel.startswith('tests/'):
        return
    expect = None
    if PIPE_DENY.match(name) and not pred:
        expect = 'deny'
    elif PIPE_ALLOW.match(name) and not pred:
        expect = 'allow'
    elif PRED_DENY.match(name) and (pred or stmt):
        expect = 'allow' if negated else 'deny'
    elif PRED_ALLOW.match(name) and (pred or stmt):
        expect = 'deny' if negated else 'allow'
    if re.search(r'by_grant|by_recovery', name):
        return
    if expect is None:
        return
    strs = [v for v in vals if isinstance(v, str) or (isinstance(v, list) and all(isinstance(x, str) for x in v))]
    if not strs:
        return
    cmd = strs[0]
    pack = rule = None
    extra_args = []
    for v in strs[1:]:
        if isinstance(v, str) and RULE_ID.match(v):
            pack, rule = v.split(':', 1)
        elif isinstance(v, str) and PACK_ID.match(v) and 'pack' in name:
            pack = v
        elif isinstance(v, str) and 'pattern' in name and re.match(r'^[a-z0-9_-]+$', v):
            rule = v
        elif isinstance(v, str) and ('rule' in name) and re.match(r'^[A-Za-z0-9_.:-]+$', v):
            rule = v
        else:
            extra_args.append(v)
    extra = {'other_args': extra_args} if extra_args else None
    cmds = cmd if isinstance(cmd, list) else [cmd]
    for c in cmds:
        add(c, expect, pack, rule, src, ('assert!(!' if negated else ('assert!(' if pred else '')) + name, 'integration', extra)


def walk(toks, rel, binds, consts, packvars, filepack):
    n = len(toks)
    i = 0
    while i < n:
        t = toks[i]
        # let pack = path::create_pack();
        if is_id(t, 'let') and i + 3 < n and is_id(toks[i + 1]) and is_p(toks[i + 2], '='):
            var = toks[i + 1][1]
            j = i + 3
            segs = []
            while j < n and is_id(toks[j]):
                segs.append(toks[j][1])
                if j + 1 < n and is_p(toks[j + 1], '::'):
                    j += 2
                else:
                    j += 1
                    break
            if segs and segs[-1] == 'create_pack':
                pk = resolve_mod_pack(rel, segs[:-1]) if segs[:-1] else filepack
                packvars[var] = pk
        # let NAME[: T] = [literal, ...];  (local literal arrays used by later for-loops)
        if is_id(t, 'let') and i + 1 < n and is_id(toks[i + 1]):
            j = i + 2
            while j < n and not is_p(toks[j], '=') and not is_p(toks[j], ';'):
                j += 1
            if j < n and is_p(toks[j], '='):
                k = j + 1
                while k < n and not is_p(toks[k], ';'):
                    k += 1
                v = lit_value(toks[j + 1:k], binds, consts)
                if isinstance(v, list):
                    consts[toks[i + 1][1]] = v
        # for PAT in ITER { BODY }
        if is_id(t, 'for'):
            j = i + 1
            pat = []
            while j < n and not is_id(toks[j], 'in'):
                pat.append(toks[j])
                j += 1
            k = j + 1
            it = []
            while k < n and not is_g(toks[k], '{'):
                it.append(toks[k])
                k += 1
            if k < n:
                items = iter_items(it, consts)
                if items:
                    for v in items:
                        b = bind_pattern(pat, v)
                        if b:
                            walk(toks[k][2], rel, {**binds, **b}, consts, dict(packvars), filepack)
                    i = k + 1
                    continue
        # assert!(PRED(..)) / assert!(!PRED(..)) / assert_eq!(PRED(..), bool)
        if (is_id(t, 'assert') or is_id(t, 'assert_eq') or is_id(t, 'assert_ne')) and i + 2 < n                 and is_p(toks[i + 1], '!') and is_g(toks[i + 2], '('):
            parts = split_commas(toks[i + 2][2])
            if parts:
                first = parts[0]
                neg = False
                while first and is_p(first[0], '!'):
                    neg = not neg
                    first = first[1:]
                if t[1] != 'assert' and len(parts) >= 2 and len(parts[1]) == 1 and is_id(parts[1][0])                         and parts[1][0][1] in ('true', 'false'):
                    want = parts[1][0][1] == 'true'
                    if t[1] == 'assert_ne':
                        want = not want
                    neg = neg ^ (not want)
                elif t[1] != 'assert':
                    first = []
                # receiver chain then NAME(group) as the whole expression
                if len(first) >= 2 and is_id(first[-2]) and is_g(first[-1], '(') and                         (PRED_DENY.match(first[-2][1]) or PRED_ALLOW.match(first[-2][1])):
                    handle_call(first[-2][1], first[-1][2], first[-2][2], rel, binds, consts, packvars,
                                filepack, neg, pred=True)
        if is_id(t) and i + 1 < n and is_g(toks[i + 1], '('):
            name = t[1]
            # statement position: start of the receiver chain follows ';' / '}' / block start
            j = i
            while j >= 2 and is_p(toks[j - 1], '.') and (is_id(toks[j - 2]) or is_g(toks[j - 2])):
                j -= 2
            stmt = (j == 0 or is_p(toks[j - 1], ';') or is_g(toks[j - 1], '{')) and                 (i + 2 >= n or is_p(toks[i + 2], ';'))
            handle_call(name, toks[i + 1][2], t[2], rel, binds, consts, packvars, filepack, False,
                        pred=False, stmt=stmt)
        if is_g(t):
            walk(t[2], rel, binds, consts, packvars, filepack)
        i += 1


def rust_files(base):
    for dp, _, fs in os.walk(base):
        for f in fs:
            if f.endswith('.rs'):
                yield os.path.join(dp, f)


for base in ('src/packs', 'tests'):
    for p in rust_files(os.path.join(ROOT, base)):
        rel = os.path.relpath(p, ROOT).replace('\\', '/')
        if rel in ('src/packs/test_template.rs', 'src/packs/test_helpers.rs'):
            continue  # example/template pack, not a real one
        try:
            items = tree(lex(open(p, encoding='utf-8').read()))
        except Exception as e:
            print('LEX FAIL', rel, e)
            continue
        consts = file_consts(items)
        walk(items, rel, {}, consts, {}, FILE_PACK.get(rel))

# TOML corpus
corpus_n = 0
for dp, _, fs in os.walk(os.path.join(ROOT, 'tests', 'corpus')):
    for f in fs:
        if not f.endswith('.toml'):
            continue
        p = os.path.join(dp, f)
        rel = os.path.relpath(p, ROOT).replace('\\', '/')
        raw = open(p, 'rb').read()
        data = tomllib.loads(raw.decode('utf-8'))
        lines = raw.decode('utf-8').split('\n')
        case_lines = [k + 1 for k, l in enumerate(lines) if l.strip() == '[[case]]']
        for idx, c in enumerate(data.get('case', [])):
            if c.get('input_kind', 'command') != 'command' or 'command' not in c:
                continue
            exp = c.get('expected', c.get('expected_decision'))
            if exp not in ('deny', 'allow'):
                continue
            log = c.get('log') or c.get('expected_log') or {}
            rule_id = c.get('rule_id') or log.get('rule_id')
            pack = log.get('pack_id')
            rule = log.get('pattern_name')
            if rule_id and ':' in rule_id:
                pack, rule = rule_id.split(':', 1)
            extra = {}
            if log.get('reason_contains'):
                extra['reason_contains'] = log['reason_contains']
            if c.get('description'):
                extra['description'] = c['description']
            line = case_lines[idx] if idx < len(case_lines) else 0
            add(c['command'], exp, pack, rule, f'{rel}:{line}', 'corpus', 'pipeline-corpus', extra)
            corpus_n += 1

# de-duplicate identical (command, expect, pack, rule, source)
seen = set()
uniq = []
for c in cases:
    k = (c['command'], c['expect'], c['pack'], c['rule'], c['source'])
    if k in seen:
        continue
    seen.add(k)
    uniq.append(c)
json.dump(uniq, open(OUT, 'w', encoding='utf-8'), indent=1, ensure_ascii=False)
from collections import Counter  # noqa: E402
print('cases', len(uniq), 'corpus', corpus_n)
print(Counter((c['level'], c['expect']) for c in uniq))
print(Counter(c['helper'] for c in uniq).most_common(40))
