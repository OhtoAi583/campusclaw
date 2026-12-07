# Local recording and browser acceptance

Recording: `reports/recording/campusclaw-demo.webm` (local, ignored by Git).
The verified recording is 1440x1000 VP9 WebM, approximately 31 seconds, under the
three-minute requirement (the final re-recording is approximately 27 seconds). Actual `make check` and `make check-security` processes
run during recording; their output is displayed live, not replayed from a log.
Teacher upload/publish, student search/submit, successful async grading,
mistake explanation and streaming solve tutor follow in the same browser video.
This is an automated local browser recording without narration. Upload deferred
because the owner has no upload destination yet.

[Machine results](evidence/browser.json) include process exits, HTTP 202 accepted,
job succeeded, explanation HTTP 200, no desktop page errors, and no horizontal
overflow at 390x844 for materials/search/assignments/platform. Screenshots are
beside the video; desktop and mobile frames were visually inspected. Model output
is real from the configured gateway. This single example does not establish
pedagogical quality, which still needs real users.

Reproduce after `python3 scripts/local-demo.py up --build --monitoring`:

```bash
PLAYWRIGHT_MODULE=/path/to/node_modules/playwright \
TEST_MYSQL_DSN='root@tcp(127.0.0.1:3306)/?parseTime=true' \
node scripts/record-demo.cjs
```

Install Playwright's matching Chromium and FFmpeg first. Optional
`CHROMIUM_EXECUTABLE` selects an existing compatible browser. Runtime API keys
are never shown in the video or evidence. Demo accounts are local-only.

The first browser run exposed invalid JSON wrapping of raw SSE evidence and a
null record crash. The final recording follows the fix and includes successful
rendering of both the answer and raw evidence panel.
