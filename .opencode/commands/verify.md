---
description: Run all standard checks (gofmt, go build/vet/test, Angular build and headless tests) and report
agent: tester
subtask: true
---

Run the standard verification from your instructions on the current working tree:
all Go checks, and the frontend build plus headless unit tests. Do not add or change
any tests in this run, and do not run integration or live checks.

Extra instructions (may be empty): $ARGUMENTS

Report with your standard report format. For every failure, include the failing
test or file and the key error lines.
