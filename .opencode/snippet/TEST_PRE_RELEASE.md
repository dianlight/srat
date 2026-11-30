---
description: Live test for PreRelease
---

fetch last main version from remote repository then /test-remote-environment full test. 
Use batch as described in docs/test/README.md, run each batch is a separate subsession but sequentially, after each test batch show me a status report with total test executed, pendings and elapsed and estimete time to finish.
Ask all question about the tests to run and which at startup and then stop only when a batch has errors or skipped tests.