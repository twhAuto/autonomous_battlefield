#!/usr/bin/env python3
"""Keep the Jenkins pipelines safe and in step with the Jenkins that runs them."""

import json
import re
import unittest
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]


def quoted(text: str) -> list[str]:
    return re.findall(r"'([^']+)'", text)


def mode_problems(pipeline: str, dsl: str) -> list[str]:
    """Where the assurance pipeline's modes, its stages and its Job DSL definition differ.

    A job runs with the parameter definition it stored at its previous build, so a
    retired mode can still arrive. The pipeline must reject any MODE outside its own
    list instead of skipping every stage and reporting success.
    """
    found = []
    declared = re.search(r'^def MODES = \[([^\]]*)\]', pipeline, re.M)
    modes = quoted(declared.group(1)) if declared else []
    if not modes:
        found.append('Jenkinsfile.assurance must declare its modes once as `def MODES = [...]`')
    if 'choices: MODES' not in pipeline:
        found.append('the MODE parameter must take its choices from MODES')
    if not re.search(r'if \(!\(params\.MODE in MODES\)\) \{\s*error\(', pipeline):
        found.append('the pipeline must fail on a MODE outside MODES')
    staged = set(re.findall(r"params\.MODE == '([^']+)'", pipeline))
    for mode in modes:
        if mode not in staged:
            found.append(f'mode {mode!r} has no stage')
    for mode in staged - set(modes):
        found.append(f'a stage handles undeclared mode {mode!r}')
    job = re.search(r"choiceParam\('MODE', \[([^\]]*)\]\)", dsl)
    if not job or quoted(job.group(1)) != modes:
        found.append('assurance.groovy must offer exactly the pipeline MODES, in order')
    if re.search(r'\btriggers\s*\{', dsl):
        found.append('the assurance job must not be scheduled: production is not kept running')
    return found


class AssurancePipelineTests(unittest.TestCase):
    def test_modes_stages_and_job_definition_agree(self):
        self.assertEqual([], mode_problems((ROOT / 'infra/jenkins/Jenkinsfile.assurance').read_text(),
                                           (ROOT / 'infra/jenkins/assurance.groovy').read_text()))

    def test_each_difference_is_reported(self):
        pipeline = ("def MODES = ['offline', 'load']\nchoice(name: 'MODE', choices: MODES)\n"
                    "if (!(params.MODE in MODES)) {\n error('x')\n}\n"
                    "when { expression { params.MODE == 'offline' } }\nwhen { expression { params.MODE == 'load' } }\n")
        dsl = "parameters { choiceParam('MODE', ['offline', 'load']) }\n"
        self.assertEqual([], mode_problems(pipeline, dsl))
        for changed in ((pipeline.replace('if (!(params.MODE in MODES))', 'if (false)'), dsl),
                        (pipeline.replace("params.MODE == 'load'", "params.MODE == 'nightly'"), dsl),
                        (pipeline, dsl.replace("'load'", "'nightly'")),
                        (pipeline, dsl + "triggers { cron('H 1 * * *') }\n")):
            self.assertTrue(mode_problems(*changed))


class DeliveryPipelineTests(unittest.TestCase):
    def setUp(self):
        self.pipeline = (ROOT / 'Jenkinsfile').read_text()
        self.main = self.pipeline.index("stage('Main delivery')")

    def test_production_credentials_appear_only_in_the_main_rollout(self):
        rollout = self.pipeline.index("stage('Production rollout')")
        self.assertLess(self.main, rollout)
        self.assertIn("branch 'main'", self.pipeline[self.main:rollout])
        for credential in ('battlefield-production-kubeconfig', 'battlefield-production-application-env'):
            self.assertNotIn(credential, self.pipeline[:rollout])
            self.assertIn(credential, self.pipeline[rollout:])
        self.assertIn("credentials('battlefield-production-kubeconfig')", self.pipeline)

    def test_the_release_file_follows_signing_and_cannot_stop_the_rollout(self):
        start = self.pipeline.index("stage('Publish release file')")
        self.assertLess(self.pipeline.index("stage('Attest, sign, and verify images')"), start)
        self.assertLess(start, self.pipeline.index("stage('Production rollout')"))
        stage = self.pipeline[start:self.pipeline.index("stage('", start + 1)]
        self.assertLess(stage.index("catchError(buildResult: 'UNSTABLE'"), stage.index('publish-release-file.py'))

    def test_publication_can_verify_the_release_it_reuses(self):
        # Without the key the build still passes, but it builds both images every time.
        start = self.pipeline.index("stage('Publish immutable images')")
        self.assertIn('battlefield-cosign-public-key', self.pipeline[start:self.pipeline.index("stage('", start + 1)])

    def test_signing_keys_are_used_only_on_main(self):
        self.assertEqual(self.pipeline[:self.main].count('signingKeys()'), 1, 'only its definition')
        self.assertEqual(self.pipeline.count('battlefield-cosign-key'), 1)

    def test_time_limits_do_not_count_the_wait_for_the_pr_lock(self):
        # One build at a time runs the parallel PR checks. Their time limit must start inside
        # the lock: stage options wrap in the order written, and a limit on the enclosing
        # stage or the pipeline would count the wait for the lock.
        pipeline = self.pipeline
        pr = pipeline.index("stage('PR verification')")
        ci = pipeline.index("stage('PR continuous integration')")
        options = pipeline[ci:pipeline.index('parallel {', ci)]
        self.assertLess(options.index("lock(resource: 'battlefield-pr-verification')"), options.index('timeout('))
        self.assertNotIn('timeout(', pipeline[pipeline.index('pipeline {'):pipeline.index('stages {')] + pipeline[pr:ci])
        # Every stage outside the lock keeps a limit of its own, and main never queues for it.
        for stage in ('Build PR images', 'Scan PR images', 'Main delivery'):
            start = pipeline.index(f"stage('{stage}')")
            self.assertIn('timeout(', pipeline[start:pipeline.index("stage('", start + 1)], stage)
        self.assertNotIn('battlefield-pr-verification', pipeline[self.main:])


class GoVersionTests(unittest.TestCase):
    def test_pinned_go_toolchains_meet_the_backend_minimum(self):
        def version(pattern, path):
            return tuple(map(int, re.search(pattern, (ROOT / path).read_text(), re.M).group(1).split('.')))

        minimum = version(r'^go ([\d.]+)$', 'backend/go.mod')
        self.assertGreaterEqual(version(r'^# Base image: golang:([\d.]+)-alpine$', 'backend/Dockerfile'), minimum)
        agent = json.loads((ROOT / 'infra/jenkins/controller-lock.json').read_text())['go']['version']
        self.assertGreaterEqual(tuple(map(int, agent.split('.'))), minimum)


if __name__ == '__main__':
    unittest.main()
