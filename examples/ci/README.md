# Publishing CI results

Build with `make build-cli` at the repository root. Copy the standalone
`bin/qali-ci` executable (on Windows, `bin/qali-ci.exe`) to the runner.
Use a trusted binary and a clean working directory for each job.

In the project's **Test runs → Automation** panel, issue a dedicated CI
credential. Store it as the masked secret `QALI_TOKEN`. Set `QALI_URL` to the
installation origin, for example `https://qali.example.org`. Plain HTTP is
accepted only for a loopback IP. Redirects are disabled. Never expose the
credential to untrusted pull requests or run scripts supplied by them.
Keep secrets out of test names, class names and suite names.

## Publish an existing file

```sh
./qali-ci -report report.xml -name smoke -key "smoke-${BUILD_ID:?}"
./qali-ci -format json -report results.json -name unit
```

Use a distinct key per project, job, attempt and report. Reuse it only
to retry an identical publication with the same credential within the API's
replay window. Omitting the key creates a new run. An interrupted upload
can leave a partial run. Retry with the original key.

Both formats accept up to 16 MiB and 10,000 results in batches of 100.
Use UTF-8 JUnit XML with a `testsuite` or `testsuites` root. The CLI uses
the class or suite path and test name, with a combined limit of 200 characters.
Duplicate names retain input order. Flaky failures and errors precede the
final outcome. Rerun failures and errors follow the first attempt. Time in
seconds rounds to milliseconds. The CLI omits console output, failure text
and other properties. To associate a test with an existing project case,
use its UUID as shown below. Unmatched results remain visible.

```xml
<testsuite name="checkout">
  <testcase name="pay" time="0.125">
    <properties>
      <property name="qali.caseId" value="11223344-5566-4788-9900-aabbccddeeff"/>
    </properties>
  </testcase>
</testsuite>
```

Native JSON accepts `passed`, `failed`, `error`, `blocked` and `skipped`.
The optional `caseId` is a UUID.

```json
{"results":[{"name":"checkout.pay","status":"passed","durationMs":125}]}
```

## Preserve the test command's status

```sh
./qali-ci -report report.xml -- ./run-tests --junit report.xml
```

Supply a fresh report path. The CLI runs the command directly, removes
`QALI_TOKEN` from its environment and routes its output to stderr. The CLI
returns the command's normal exit status even if upload fails, including
zero. Failure to start returns 127. Without a command, successful publication
returns 0 and failed publication returns 1. Usage errors return 2.

Stdout contains one JSON object. Check `uploaded` independently of the test
outcome. `testExit` is null for upload only. The run link requires human
access to the project. It is empty if no run was obtained.

```json
{"version":1,"testExit":7,"uploaded":false,"runUrl":"","total":2,"accepted":0,"rejected":0,"unmatched":0,"error":"http_401"}
```

## CI steps

These snippets assume a trusted POSIX runner with the executable and
`report.xml` in the working directory. Preserve the report on test failure.
Use only a project CI credential. Publication requires no provider API token.

- **GitHub Actions** — append [the step](github-step.yml) to the job's
  `steps` after testing. Configure the repository variable `QALI_URL` and
  Actions secret `QALI_TOKEN`. Use a separate key per matrix entry.
- **GitLab CI/CD** — merge [the job](gitlab.yml) into a pipeline with a
  test stage. Pass the report as an `artifacts:when: always` file and provision
  the executable in the publish job. Restrict the job and protected variables
  to trusted refs. Mask the token.
- **Jenkins** — use [this shell script](jenkins.sh) in an Execute shell
  step with secret text bound to `QALI_TOKEN`. In a Pipeline use an
  `always` post action with the same workspace and credential binding.
- **TeamCity** — use [this script](teamcity.sh) in a Command Line custom
  script step configured to run even if earlier steps fail. Define
  `env.QALI_URL`, password parameter `env.QALI_TOKEN` and
  `env.QALI_BUILD_ID` set to `%teamcity.build.id%`.

The integration suite checks both YAML snippets and shell syntax and
executes all four examples against a local Qali API with a fixture report.
