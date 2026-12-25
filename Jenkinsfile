// Jenkins CI entry point: verify pull requests targeting dev/main; on main, build the changed
// images and publish the signed release file, which a separate job deploys. Other branches skip
// these stages. Scripts under scripts/ci and scripts/test implement the individual steps.

// Shared step bodies keep the pull-request and main checks identical.
def frontendChecks() {
    dir('frontend') {
        sh 'npm ci --ignore-scripts'
        sh 'npm run format:check'
        sh 'npm run lint'
        sh 'npm test -- --coverage'
        sh 'npm run build'
        sh 'npx playwright install chromium'
        // Executors share the host: give Playwright its own network, away from container changes.
        sh '../scripts/test/run-e2e.sh'
        // Browser-test evidence must survive the run; an empty archive would hide it.
        sh 'test -s playwright-report/index.html'
    }
}

def deploymentScriptChecks() {
    sh '''
        ./scripts/test/test-deployment.sh
        ./scripts/test/test-docker-context.sh
        ./scripts/test/test-frontend-image.sh
    '''
}

def withGhcr(Closure body) {
    withGhcr([], body)
}

def withGhcr(List extraBindings, Closure body) {
    def ghcr = usernamePassword(credentialsId: 'battlefield-ghcr', usernameVariable: 'GHCR_USER', passwordVariable: 'GHCR_TOKEN')
    withCredentials([ghcr] + extraBindings) {
        body()
    }
}

def signingKeys() {
    return [
        file(credentialsId: 'battlefield-cosign-key', variable: 'COSIGN_KEY_FILE'),
        string(credentialsId: 'battlefield-cosign-password', variable: 'COSIGN_PASSWORD'),
        file(credentialsId: 'battlefield-cosign-public-key', variable: 'COSIGN_PUBLIC_KEY_FILE')
    ]
}

pipeline {
    // A single trusted agent runs every build; parallel stages share its host.
    agent { label 'battlefield-production' }

    options {
        buildDiscarder(logRotator(numToKeepStr: '20'))
        disableConcurrentBuilds()
        skipDefaultCheckout(true)
        timestamps()
        // Time limits sit on the stages: a pipeline-level limit would also count the wait for the PR lock.
    }

    environment {
        BACKEND_IMAGE = 'autonomous-battlefield-backend'
        FRONTEND_IMAGE = 'autonomous-battlefield-frontend'
        GO_COVERAGE_MIN = '80'
    }

    parameters {
        booleanParam(name: 'REBUILD_IMAGES', defaultValue: false,
            description: 'On main, build both images even if their sources did not change, for example to pick up system package fixes.')
    }

    stages {
        stage('Checkout') {
            when {
                anyOf {
                    changeRequest target: 'main'
                    changeRequest target: 'dev'
                    branch 'main'
                }
            }
            steps {
                deleteDir()
                checkout scm
                script {
                    env.CI_WORK_ROOT = "${pwd(tmp: true)}/autonomous-battlefield"
                    env.GOCACHE = "${env.CI_WORK_ROOT}/cache/go-build"
                    env.GOTMPDIR = "${env.CI_WORK_ROOT}/tmp/go"
                    env.TMPDIR = "${env.CI_WORK_ROOT}/tmp/general"
                    sh 'mkdir -p "${GOCACHE}" "${GOTMPDIR}" "${TMPDIR}"'
                    env.IMAGE_TAG = sh(
                        script: 'git rev-parse HEAD',
                        returnStdout: true
                    ).trim()
                    currentBuild.displayName = "#${env.BUILD_NUMBER} ${env.IMAGE_TAG.take(12)}"
                }
            }
        }

        stage('PR verification') {
            when {
                anyOf {
                    changeRequest target: 'main'
                    changeRequest target: 'dev'
                }
            }
            stages {
                stage('PR continuous integration') {
                    options {
                        // These checks take every CPU; a second build starting them starves the first past its test time limits.
                        // Options wrap in the order written, so the time limit starts once the lock is held.
                        lock(resource: 'battlefield-pr-verification')
                        timeout(time: 30, unit: 'MINUTES')
                    }
                    parallel {
                        stage('Host load record') {
                            steps {
                                // Keeps sampling after this step returns; the stage's post step stops it.
                                sh 'nohup ./scripts/ci/record-host-load.sh record artifacts/host-load.tsv >/dev/null 2>&1 &'
                            }
                        }

                        stage('Go lint') {
                            steps {
                                sh './scripts/ci/lint-go.sh'
                            }
                        }

                        stage('Backend tests and coverage') {
                            steps {
                                sh './scripts/test/with-test-postgres.sh ./scripts/test/test-backend.sh'
                            }
                        }

                        stage('Source security and policy') {
                            steps {
                                sh './scripts/ci/security-and-policy.sh'
                            }
                        }

                        stage('Fuzz smoke') {
                            steps {
                                sh 'FUZZ_SECONDS=5 ./scripts/test/fuzz-smoke.sh'
                            }
                        }

                        stage('Deterministic AI evaluation') {
                            steps {
                                sh './scripts/test/test-ai-evals.sh'
                            }
                        }

                        stage('Frontend tests and coverage') {
                            steps {
                                script { frontendChecks() }
                            }
                        }

                        stage('Deployment script checks') {
                            steps {
                                script { deploymentScriptChecks() }
                            }
                        }
                    }
                    post {
                        always {
                            sh './scripts/ci/record-host-load.sh finish artifacts/host-load.tsv'
                            script {
                                def summaryFile = '.jenkins-coverage-check.md'
                                def summaryStatus = sh(
                                    script: "./scripts/ci/coverage-check-summary.sh > ${summaryFile}",
                                    returnStatus: true
                                )
                                def summary = fileExists(summaryFile)
                                    ? readFile(summaryFile).trim()
                                    : 'Coverage reports could not be summarized. Open the Jenkins build for details.'
                                def conclusion = summaryStatus == 0 ? 'SUCCESS' : 'FAILURE'

                                publishChecks(
                                    name: 'Coverage',
                                    title: summaryStatus == 0
                                        ? 'Backend and frontend coverage requirements met'
                                        : 'Coverage requirements not met or reports unavailable',
                                    summary: summary,
                                    detailsURL: "${env.BUILD_URL}console",
                                    status: 'COMPLETED',
                                    conclusion: conclusion
                                )
                            }
                        }
                    }
                }

                stage('Build PR images') {
                    options { timeout(time: 15, unit: 'MINUTES') }
                    steps {
                        sh './scripts/ci/build-images.sh'
                    }
                }

                stage('Scan PR images') {
                    options { timeout(time: 15, unit: 'MINUTES') }
                    steps {
                        sh './scripts/ci/scan-images.sh "${IMAGE_TAG}"'
                    }
                }
            }
        }

        stage('Main release') {
            when {
                beforeOptions true
                branch 'main'
            }
            options {
                timeout(time: 45, unit: 'MINUTES')
            }
            stages {
                stage('Main quality reports') {
                    parallel {
                        stage('Main Go lint') {
                            steps {
                                sh './scripts/ci/lint-go.sh'
                            }
                        }

                        stage('Main backend coverage') {
                            steps {
                                sh './scripts/test/with-test-postgres.sh ./scripts/test/test-backend.sh'
                            }
                        }

                        stage('Main source security and policy') {
                            steps {
                                sh './scripts/ci/security-and-policy.sh'
                            }
                        }

                        stage('Main frontend coverage') {
                            steps {
                                script { frontendChecks() }
                            }
                        }

                        stage('Main deterministic AI evaluation') {
                            steps {
                                sh './scripts/test/test-ai-evals.sh'
                            }
                        }

                        stage('Main deployment script checks') {
                            steps {
                                script { deploymentScriptChecks() }
                            }
                        }
                    }
                }

                stage('Publish immutable images') {
                    steps {
                        script {
                            // The public key verifies the latest release file, which decides what to reuse.
                            withGhcr([file(credentialsId: 'battlefield-cosign-public-key', variable: 'COSIGN_PUBLIC_KEY_FILE')]) {
                                sh './scripts/ci/with-ghcr-auth.sh ./scripts/ci/publish-images.sh'
                            }
                        }
                    }
                }

                stage('Scan published images') {
                    steps {
                        script {
                            withGhcr {
                                sh './scripts/ci/with-ghcr-auth.sh ./scripts/ci/scan-published-images.sh'
                            }
                        }
                    }
                }

                stage('Attest, sign, and verify images') {
                    steps {
                        script {
                            withGhcr(signingKeys()) {
                                sh './scripts/ci/with-ghcr-auth.sh ./scripts/ci/attest-and-sign-images.sh'
                            }
                        }
                    }
                }

                stage('Publish release file') {
                    steps {
                        script {
                            withGhcr(signingKeys()) {
                                sh './scripts/ci/with-ghcr-auth.sh python3 ./scripts/ci/publish-release-file.py'
                            }
                        }
                    }
                }
            }
        }
    }

    post {
        always {
            script {
                if (env.CI_WORK_ROOT) {
                    dir(env.CI_WORK_ROOT) {
                        deleteDir()
                    }
                }
            }
            archiveArtifacts(
                artifacts: 'artifacts/**/*,backend/coverage.out,backend/coverage-total.txt,frontend/coverage/**/*,frontend/test-results/**/*',
                allowEmptyArchive: true,
                fingerprint: true
            )
            // Archived separately: when the browser tests ran, their report must not go missing
            // unnoticed, so this archive is not allowed to come back empty.
            script {
                if (fileExists('frontend/playwright-report/index.html')) {
                    archiveArtifacts(
                        artifacts: 'frontend/playwright-report/**/*',
                        allowEmptyArchive: false,
                        fingerprint: true
                    )
                } else {
                    echo 'No Playwright report was produced; browser-test evidence is unavailable for this build.'
                }
            }
        }
        success {
            script {
                if (env.CHANGE_ID) {
                    echo "CI verified pull request ${env.CHANGE_ID} at ${env.IMAGE_TAG}."
                } else if (env.BRANCH_NAME == 'main') {
                    echo "Published a release that is not deployed yet. To deploy it, pin ${readFile('artifacts/release/reference.txt').trim()}"
                } else {
                    echo "No action is configured for a direct ${env.BRANCH_NAME} branch push."
                }
            }
        }
        failure {
            echo "Jenkins build ${env.BUILD_NUMBER} failed. Review the failed stage."
        }
    }
}
