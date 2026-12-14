"""Synthetic checkout only. No real Rex, provider, user config or meeting data."""
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import review


class ReviewTests(unittest.TestCase):
    def setUp(self):
        tmp = tempfile.TemporaryDirectory()
        self.addCleanup(tmp.cleanup)
        self.addCleanup(os.chdir, Path.cwd())
        os.chdir(tmp.name)
        env = patch.dict(os.environ, {'HOME': tmp.name, 'PATH': '/usr/bin:/bin',
                                     'GIT_CONFIG_NOSYSTEM': '1', 'REX_BLOCK': 'fake-pane',
                                     'REX_SERVER': 'unix:fake', 'ANTHROPIC_API_KEY': 'sentinel'}, clear=True)
        env.start()
        self.addCleanup(env.stop)
        review.git('init', '-q')
        # Build a disposable baseline directly from fixture bytes, without a commit.
        Path('README.md').write_text('before')
        review.git('add', 'README.md')
        self.tree = review.git('write-tree')
        real_git = review.git
        git = patch.object(review, 'git', side_effect=lambda *args:
                           self.tree if args[0] == 'rev-parse' else real_git(*args))
        git.start()
        self.addCleanup(git.stop)
        Path('README.md').write_text('after')
        Path('docs').mkdir()
        Path('docs/change.md').write_text('new')
        Path('docs/unrelated.md').write_text('never send this')
        self.request = dict(spec='review docs', checks='fixture test', changes=['README.md', 'docs/change.md'],
                            context=[], previous='none')
        self.answer = dict(verdict='APPROVED', reviewed=self.request['changes'], summary='all checked', findings=[])
        self.raw = review.snapshot(self.request)
        self.fake('rex', '''
import json, subprocess, sys
a = sys.argv
assert '--wait' in a and '--focus=false' in a and '--shell=none' in a
assert a[a.index('-s')+1] == 'fake-pane'
assert 'review docs' not in str(a)
p = subprocess.run(a[a.index('--')+1:], cwd=a[a.index('-c')+1], stdout=subprocess.PIPE)
print(json.dumps({'window_id':'fake-window','block_ids':['fake-block']}))
sys.exit(p.returncode)
''')
        self.claude(self.answer)
        # Never use PATH lookup for the two review executables during tests.
        which = patch.object(review.shutil, 'which', side_effect=lambda name: str(Path.cwd() / name))
        which.start()
        self.addCleanup(which.stop)
        platform = patch.object(sys, 'platform', 'darwin')
        platform.start()
        self.addCleanup(platform.stop)
        review.MARKER.write_text(review.binding(Path.cwd()))

    def fake(self, name, code):
        p = Path(name)
        p.write_text('#!' + sys.executable + '\n' + code)
        p.chmod(0o700)

    def claude(self, result, model='claude-opus-test', fenced=False):
        body = json.dumps(result)
        if fenced:
            body = '```json\n' + body + '\n```'
        envelope = dict(type='result', subtype='success', is_error=False, modelUsage={model: {}},
                        result=body)
        self.fake('claude', '''
import json, os, sys
args = sys.argv
assert args[args.index('--model')+1] == 'opus' and args[args.index('--tools')+1] == ''
assert '--no-session-persistence' in args and '--strict-mcp-config' in args
assert 'ANTHROPIC_API_KEY' not in os.environ
packet = json.load(sys.stdin)
assert packet['changes']['README.md']['before'] == 'before'
assert packet['changes']['docs/change.md']['before'] is None
assert 'never send this' not in str(packet)
assert 'identity-sentinel' not in str(packet)
''' + 'print(' + repr(json.dumps(envelope)) + ')')

    def run_round(self):
        return review.review(self.request, self.raw)

    def test_fix_then_approve(self):
        self.claude(dict(self.answer, verdict='NEEDS_WORK', findings=[
            dict(location='README.md:1', problem='missing detail', fix='add detail')]))
        first = self.run_round()
        self.assertEqual(first['verdict'], 'NEEDS_WORK')
        Path('README.md').write_text('fixed')
        self.request['previous'] = 'added detail'
        self.raw = review.snapshot(self.request)
        self.claude(self.answer)
        second = self.run_round()
        self.assertEqual(second['verdict'], 'APPROVED')
        self.assertNotEqual(first['sha256'], second['sha256'])

    def test_changed_snapshot(self):
        Path('README.md').write_text('different')
        with self.assertRaisesRegex(ValueError, 'stale'):
            self.run_round()

    def test_fail_closed(self):
        self.claude(self.answer, model='claude-sonnet-test')
        with self.assertRaisesRegex(ValueError, 'unexpected model identity'):
            self.run_round()
        self.fake('claude', 'print("APPROVED")')
        with self.assertRaisesRegex(ValueError, 'JSON envelope'):
            self.run_round()
        review.MARKER.unlink()
        with self.assertRaisesRegex(ValueError, 'not enabled'):
            self.run_round()

    def test_fenced_verdict(self):
        self.claude(self.answer, fenced=True)
        self.assertEqual(self.run_round()['verdict'], 'APPROVED')

    def test_failure_stage_without_raw_output(self):
        self.fake('claude', 'import sys; print("sensitive", file=sys.stderr); sys.exit(7)')
        with self.assertRaisesRegex(ValueError, '^review worker: Claude exited 7$'):
            self.run_round()
        self.fake('rex', 'import sys; print("sensitive"); sys.exit(8)')
        with self.assertRaisesRegex(ValueError, '^Rex exited 8 without a worker report$'):
            self.run_round()

    def test_identity_not_sent_as_context_or_new_change(self):
        Path('AGENTS.md').write_text('Rules\nDo not create or rewrite commits identity-sentinel\n')
        self.request['context'] = ['AGENTS.md']
        self.raw = review.snapshot(self.request)
        self.assertNotIn(b'identity-sentinel', self.raw)
        self.assertEqual(self.run_round()['verdict'], 'APPROVED')
        with self.assertRaisesRegex(ValueError, 'Git identity policy changed'):
            review.snapshot(dict(self.request, context=[], changes=['AGENTS.md']))

    def test_existing_identity_masked_on_both_sides_and_policy_changes_blocked(self):
        path = Path('AGENTS.md')
        policy = 'Do not create or rewrite commits identity-sentinel\n'
        path.write_text('Rules\n' + policy)
        review.git('add', 'AGENTS.md')
        self.tree = review.git('write-tree')
        path.write_text('Updated rules\n' + policy)
        self.request['changes'].append('AGENTS.md')
        self.claude(self.answer)
        self.raw = review.snapshot(self.request)
        self.assertNotIn(b'identity-sentinel', self.raw)
        pair = json.loads(self.raw)['changes']['AGENTS.md']
        for side in ('before', 'after'):
            self.assertIn('[Git identity policy omitted]', pair[side])
        self.assertEqual(self.run_round()['verdict'], 'APPROVED')
        for replacement in ('Rules\n' + policy.replace('sentinel', 'edited'), 'Rules\n', None):
            with self.subTest(replacement=replacement):
                if replacement is None:
                    path.unlink()
                else:
                    path.write_text(replacement)
                with self.assertRaisesRegex(ValueError, 'Git identity policy changed'):
                    review.snapshot(self.request)

    def test_bad_scope(self):
        Path('docs/link.md').symlink_to('change.md')
        for path in ('docs/link.md', '../README.md', 'docs/future-work.local.md', 'docs',
                     'docs/../README.md', '.git/config', 'docs/incident-handoff.md'):
            with self.subTest(path=path), self.assertRaises(ValueError):
                review.snapshot(dict(self.request, changes=[path]))

    def test_invalid_verdict(self):
        for fields in [dict(reviewed=[]), dict(verdict='NEEDS_WORK'), dict(findings=[{}]),
                       dict(verdict='OK'), dict(summary='')]:
            with self.assertRaises(ValueError):
                review.validate(dict(self.answer, **fields), self.request['changes'])


if __name__ == '__main__':
    unittest.main()
