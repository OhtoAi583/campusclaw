// Records live checks and browser actions. Requires Playwright and the local demo.
const { chromium } = require(process.env.PLAYWRIGHT_MODULE || 'playwright');
const { spawn } = require('node:child_process');
const fs = require('node:fs/promises');
const path = require('node:path');
const root = path.resolve(__dirname, '..');
const base = 'http://127.0.0.1:18088';
const output = path.join(root, 'reports/recording');

(async () => {
  await fs.mkdir(output, { recursive: true });
  const browser = await chromium.launch({ headless: true, executablePath: process.env.CHROMIUM_EXECUTABLE || undefined });
  const context = await browser.newContext({ viewport: { width: 1440, height: 1000 },
    recordVideo: { dir: output, size: { width: 1440, height: 1000 } }, locale: 'zh-CN' });
  const page = await context.newPage();
  page.setDefaultTimeout(20000);
  const errors = [];
  page.on('pageerror', error => errors.push(error.message));
  const started = Date.now();
  const evidence = { started_at: new Date().toISOString(), steps: [] };
  async function pause() { await page.waitForTimeout(900); }
  async function screenshot(name) {
    await page.screenshot({ path: path.join(output, name + '.png'), fullPage: true });
  }
  async function login(username) {
    await context.clearCookies();
    await page.goto(base);
    await page.getByLabel('账号').fill(username);
    await page.getByLabel('口令').fill('CampusDemo2026!');
    await page.getByRole('button', { name: '登录', exact: true }).click();
    await page.waitForURL(base + '/');
    await page.locator('.brand-sub').waitFor();
  }
  async function command(target) {
    let text = '$ make ' + target + '\n';
    let queue = Promise.resolve();
    await page.setContent('<html><body style="margin:0;padding:28px;background:#151719;color:#dce8df;font:17px monospace"><h2>CampusClaw · Live verification</h2><pre style="white-space:pre-wrap"></pre></body></html>');
    const code = await new Promise((resolve, reject) => {
      const child = spawn('make', [target], { cwd: root, env: process.env });
      function append(chunk) {
        text += chunk.toString().replace(/\u001b\[[0-9;]*m/g, '');
        queue = queue.then(() => page.locator('pre').evaluate((el, value) => { el.textContent = value; }, text.split('\n').slice(-43).join('\n')));
      }
      child.stdout.on('data', append);
      child.stderr.on('data', append);
      child.on('error', reject);
      child.on('close', resolve);
    });
    await queue;
    await fs.writeFile(path.join(output, target + '.txt'), text);
    evidence.steps.push({ command: 'make ' + target, exit_code: code });
    if (code !== 0) throw new Error(target + ' failed: ' + code);
    await pause();
  }
  try {
    await command('check');
    await command('check-security');
    await login('teacher_a');
    await page.getByRole('button', { name: '上传材料', exact: true }).click();
    await page.locator('input[type=file]').setInputFiles({ name: 'delivery-demo.md', mimeType: 'text/markdown',
      buffer: Buffer.from('# 验收材料\n阅读教学的导入环节先联系学生经验，再提出问题。通过概括与仿写巩固理解。') });
    await page.locator('.dialog').waitFor({ state: 'hidden' });
    await screenshot('teacher-materials');
    evidence.steps.push({ ui: 'teacher upload', result: 'passed' });
    await page.goto(base + '/assignments');
    const title = '交付验收作业 ' + new Date().toISOString();
    await page.getByPlaceholder('作业标题').fill(title);
    await page.locator('input[type=datetime-local]').fill('2027-01-01T18:00');
    await page.getByPlaceholder('作业要求（题目、字数、评分口径等）').fill('请说明阅读课导入环节的两个作用，并举一个教学例子。');
    await page.getByRole('button', { name: '发布', exact: true }).click();
    await page.getByText(title, { exact: true }).first().waitFor();
    evidence.steps.push({ ui: 'teacher publish', result: 'passed' });
    await login('student_a1');
    await page.goto(base + '/search');
    await page.getByPlaceholder('在本班材料里检索，例如：阅读课的导入环节').fill('阅读教学 导入环节');
    await page.locator('form button[type=submit]').click();
    await page.waitForTimeout(1200);
    await screenshot('student-search');
    await page.goto(base + '/assignments');
    await page.getByText(title, { exact: true }).first().click();
    await page.locator('textarea').fill('导入就是老师开始上课。');
    const accepted = page.waitForResponse(r => r.url().endsWith('/submit') && r.request().method() === 'POST');
    await page.getByRole('button', { name: '提交作业', exact: true }).click();
    const response = await accepted;
    if (response.status() !== 202) throw new Error('submission failed');
    const submission = await response.json();
    let job;
    for (let attempt = 0; attempt < 35; attempt++) {
      job = await (await context.request.get(base + '/api/jobs/' + submission.job_id)).json();
      if (job.status === 'succeeded' || job.status === 'failed') break;
      await page.waitForTimeout(1000);
    }
    evidence.steps.push({ ui: 'student submit', http_status: 202, job_status: job.status });
    await page.waitForTimeout(1200);
    await screenshot('student-grading');
    const explain = page.getByRole('button', { name: '生成错题讲解', exact: true });
    if (await explain.count()) {
      const result = page.waitForResponse(r => r.url().endsWith('/explain'), { timeout: 40000 });
      await explain.click();
      const response = await result;
      evidence.steps.push({ ui: 'mistake explanation', http_status: response.status() });
      await pause();
      await screenshot('student-explanation');
    }
    await page.goto(base + '/platform');
    await page.locator('.app-card').filter({ hasText: '解题' }).click();
    await page.getByPlaceholder('向这个应用提问…').fill('怎样分析阅读课导入环节？请先给一个引导问题。');
    await page.getByRole('button', { name: '发送', exact: true }).click();
    await page.getByRole('button', { name: '发送', exact: true }).waitFor({ timeout: 40000 });
    await pause();
    await screenshot('student-ai');
    evidence.steps.push({ ui: 'solve tutor', result: 'response completed' });
    evidence.desktop_errors = errors;
    evidence.duration_seconds = (Date.now() - started) / 1000;
    await page.goto(base + '/assignments');
    await context.close();
    const video = await page.video().path();
    await fs.rename(video, path.join(output, 'campusclaw-demo.webm'));
    const mobile = await browser.newContext({ viewport: { width: 390, height: 844 }, locale: 'zh-CN' });
    const small = await mobile.newPage();
    await small.goto(base);
    await small.getByLabel('账号').fill('student_a1');
    await small.getByLabel('口令').fill('CampusDemo2026!');
    await small.getByRole('button', { name: '登录', exact: true }).click();
    await small.waitForURL(base + '/');
    for (const route of ['/', '/search', '/assignments', '/platform']) {
      await small.goto(base + route);
      await small.waitForTimeout(500);
      const overflow = await small.evaluate(() => document.documentElement.scrollWidth > innerWidth);
      evidence.steps.push({ mobile: route, overflow });
      await small.screenshot({ path: path.join(output, 'mobile-' + (route.slice(1) || 'materials') + '.png'), fullPage: true });
    }
    await mobile.close();
    await fs.writeFile(path.join(root, 'reports/evidence/browser.json'), JSON.stringify(evidence, null, 2) + '\n');
    console.log(JSON.stringify(evidence, null, 2));
  } finally {
    await browser.close();
  }
})().catch(error => { console.error(error); process.exitCode = 1; });
