const $ = id => document.getElementById(id);
const state = {
  mode: 'experiment',
  filter: 'all',
  activityFilter: 'all',
  tab: 'activity',
  selected: null,
  records: [],
  recordsSignature: '',
  tasks: [],
  activity: [],
  activitySignature: '',
  refreshing: false
};

function element(tag, text = '', className = '') {
  const node = document.createElement(tag);
  node.textContent = String(text);
  if (className) node.className = className;
  return node;
}
function clear(node) { node.replaceChildren(); }
function dateLabel(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? 'Time unknown' : date.toLocaleString([], { month: 'short', day: 'numeric', hour: 'numeric', minute: '2-digit' });
}
function timeLabel(value) {
  const date = new Date(value);
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleTimeString([], { hour: 'numeric', minute: '2-digit', second: '2-digit' });
}
function short(value, length = 12) { return value ? String(value).slice(0, length) : '—'; }
function statusClass(value) {
  const word = String(value || '').toLowerCase();
  return ['pass', 'fail', 'error', 'running', 'queued'].includes(word) ? word : '';
}
function message(id, value, error = false) {
  const node = $(id);
  node.textContent = value;
  node.classList.toggle('error', error);
}
async function api(path, options) {
  const response = await fetch(path, options);
  const body = await response.json().catch(() => ({}));
  if (!response.ok) throw Error(body.error || `Request failed (${response.status})`);
  return body;
}
async function textOr(path, fallback) {
  try {
    const response = await fetch(path);
    return response.ok ? await response.text() : fallback;
  } catch { return fallback; }
}
function selectedKey() { return state.selected ? `${state.selected.type}:${state.selected.id}` : ''; }
function isSelected(type, id) { return selectedKey() === `${type}:${id}`; }

function setMode(mode) {
  state.mode = mode;
  $('experiment-form').hidden = mode !== 'experiment';
  $('observe-form').hidden = mode !== 'observe';
  for (const button of document.querySelectorAll('[data-mode]')) {
    const active = button.dataset.mode === mode;
    button.classList.toggle('selected', active);
    button.setAttribute('aria-pressed', String(active));
  }
}
function setFilter(filter) {
  state.filter = filter;
  for (const button of document.querySelectorAll('[data-filter]')) {
    const active = button.dataset.filter === filter;
    button.classList.toggle('selected', active);
    button.setAttribute('aria-pressed', String(active));
  }
  renderRecords();
}
function setActivityFilter(filter) {
  state.activityFilter = filter;
  state.activitySignature = '';
  for (const button of document.querySelectorAll('[data-activity-filter]')) {
    const active = button.dataset.activityFilter === filter;
    button.classList.toggle('selected', active);
    button.setAttribute('aria-pressed', String(active));
  }
  renderActivity();
}
function setTab(tab) {
  state.tab = tab;
  for (const button of document.querySelectorAll('[data-tab]')) {
    const active = button.dataset.tab === tab;
    button.classList.toggle('selected', active);
    button.setAttribute('aria-selected', String(active));
  }
  for (const name of ['activity', 'changes', 'evaluation']) {
    $(name + '-panel').hidden = name !== tab;
  }
}
function updateTaskHelp() {
  const task = state.tasks.find(item => item.ID === $('task').value);
  $('task-help').textContent = task
    ? `${task.Goal} · ${Math.round(task.TimeoutSeconds / 60)} min agent limit`
    : 'Choose a task to see its goal and time limit.';
}
async function loadTasks() {
  try {
    state.tasks = await api('/api/tasks');
    const select = $('task');
    const prior = select.value;
    clear(select);
    for (const task of state.tasks) {
      const option = element('option', `${task.ID} · ${task.Goal.slice(0, 64)}${task.Goal.length > 64 ? '…' : ''}`);
      option.value = task.ID;
      select.append(option);
    }
    if (state.tasks.some(task => task.ID === prior)) select.value = prior;
    $('start').disabled = state.tasks.length === 0;
    updateTaskHelp();
  } catch (error) {
    message('message', `Could not load tasks: ${error.message}`, true);
  }
}
function normalizeRecords(jobs, runs, observed) {
  const records = [];
  const coveredRuns = new Set();
  for (const job of jobs) {
    if (job.result_committed && job.run_id) coveredRuns.add(job.run_id);
    records.push({
      type: 'job', id: job.id, title: job.task, kind: 'CONTROLLED',
      detail: `${job.agent === 'codex' ? 'Codex CLI' : 'Claude Code'} · ${dateLabel(job.started_at)}`,
      status: job.state, timestamp: Date.parse(job.started_at) || 0,
      active: job.state === 'queued' || job.state === 'running'
    });
  }
  for (const run of runs) {
    if (coveredRuns.has(run.ID)) continue;
    records.push({
      type: 'run', id: run.ID, title: run.Task, kind: 'CONTROLLED',
      detail: `${run.Agent} · ${dateLabel(run.StartedAt)}`,
      status: run.Verdict, timestamp: Date.parse(run.StartedAt) || 0, active: false
    });
  }
  for (const session of observed) {
    const project = session.project?.split('/').filter(Boolean).pop() || session.project || 'Project';
    records.push({
      type: 'observed', id: session.id, title: project, kind: 'OBSERVED',
      detail: `Claude Code · ${dateLabel(session.last_at)}`,
      status: session.ended ? 'Ended' : 'Live',
      timestamp: Date.parse(session.last_at) || 0, active: !session.ended
    });
  }
  return records.sort((a, b) => b.timestamp - a.timestamp);
}
function renderRecords() {
  const search = $('record-search').value.trim().toLowerCase();
  const filtered = state.records.filter(record => {
    if (state.filter === 'active' && !record.active) return false;
    if (state.filter === 'finished' && (record.active || record.type === 'observed')) return false;
    if (state.filter === 'observed' && record.type !== 'observed') return false;
    return !search || `${record.title} ${record.detail} ${record.status} ${record.kind}`.toLowerCase().includes(search);
  });
  $('record-count').textContent = String(filtered.length);
  const list = $('records');
  clear(list);
  if (!filtered.length) {
    list.append(element('p', state.records.length ? 'No records match this view.' : 'No runs yet. Start an experiment above.', 'muted'));
    return;
  }
  const fragment = document.createDocumentFragment();
  for (const record of filtered.slice(0, 100)) {
    const button = element('button', '', 'record');
    button.type = 'button';
    button.classList.toggle('selected', isSelected(record.type, record.id));
    const top = element('span', '', 'record-top');
    top.append(element('span', record.kind, 'record-type'), element('span', record.status, 'mini-status ' + statusClass(record.status)));
    const bottom = element('span', '', 'record-bottom');
    bottom.append(element('span', record.detail));
    button.append(top, element('span', record.title, 'record-title'), bottom);
    button.onclick = () => openRecord(record.type, record.id);
    fragment.append(button);
  }
  list.append(fragment);
}
async function loadRecords() {
  try {
    const [runs, jobs, observed] = await Promise.all([api('/api/runs'), api('/api/jobs'), api('/api/observed')]);
    const records = normalizeRecords(jobs, runs, observed);
    const signature = JSON.stringify(records);
    if (signature !== state.recordsSignature) {
      state.records = records;
      state.recordsSignature = signature;
      renderRecords();
    }
    const active = state.records.filter(record => record.active).length;
    $('header-count').textContent = `${active} active · ${state.records.length} records`;
    const controlled = state.records.filter(record => record.kind === 'CONTROLLED').length;
    const observedCount = state.records.filter(record => record.kind === 'OBSERVED').length;
    const counts = $('overview-counts');
    clear(counts);
    for (const [value, label] of [[controlled, 'controlled runs'], [observedCount, 'observed sessions'], [active, 'active now']]) {
      const item = element('span');
      item.append(element('strong', value), document.createTextNode(label));
      counts.append(item);
    }
  } catch (error) {
    $('header-count').textContent = 'Records unavailable';
    if (!state.records.length) $('records').replaceChildren(element('p', `Could not load records: ${error.message}`, 'muted'));
  }
}
function openRecord(type, id) {
  state.selected = { type, id };
  state.activitySignature = '';
  setTab('activity');
  renderRecords();
  if (innerWidth <= 780) document.querySelector('.workspace').scrollIntoView({ behavior: 'smooth', block: 'start' });
  if (type === 'job') return showJob(id);
  if (type === 'run') return showRun(id);
  return showObserved(id);
}
function sameSelection(type, id) { return isSelected(type, id); }

function showFrame({ kicker, title, description, status, progress, metrics, canCancel = false }) {
  $('empty').hidden = true;
  $('detail').hidden = false;
  $('detail-kicker').textContent = kicker;
  $('title').textContent = title;
  $('detail-description').textContent = description;
  $('verdict').textContent = status;
  $('verdict').className = 'status-pill ' + statusClass(status);
  $('cancel').hidden = !canCancel;
  renderProgress(progress);
  const grid = $('metrics');
  clear(grid);
  for (const [label, value] of metrics) {
    const card = element('div', '', 'metric');
    card.append(element('small', label), element('strong', value ?? '—'));
    grid.append(card);
  }
  setTab(state.tab);
}
function renderProgress(stage) {
  const root = $('progress');
  root.hidden = stage === null;
  clear(root);
  if (stage === null) return;
  const steps = ['Queued', 'Agent working', 'Evaluation', 'Outcome recorded'];
  steps.forEach((label, index) => {
    const node = element('div', '', 'progress-step ' + (index < stage ? 'done' : index === stage ? 'current' : ''));
    node.append(element('span', String(index + 1).padStart(2, '0')), element('strong', label));
    root.append(node);
  });
}
function setActivity(items) {
  state.activity = items;
  $('activity-count').textContent = items.length ? String(items.length) : '';
  renderActivity();
}
function renderActivity() {
  const items = state.activity.filter(item => state.activityFilter === 'all' || item.category === state.activityFilter);
  const signature = `${selectedKey()}|${state.activityFilter}|${items.length}|${items.at(-1)?.id || ''}`;
  if (signature === state.activitySignature) return;
  state.activitySignature = signature;
  const root = $('activity');
  clear(root);
  if (!items.length) {
    root.append(element('p', state.activity.length ? 'No activity in this filter.' : 'No activity has been recorded yet.', 'empty-panel'));
    return;
  }
  const fragment = document.createDocumentFragment();
  for (const item of items.slice(-300)) {
    const row = element('div', '', 'timeline-item' + (item.error ? ' error' : '') + (item.category === 'checks' ? ' check' : ''));
    row.append(element('span', item.category === 'checks' ? '✓' : item.category === 'tools' ? '↗' : '·', 'timeline-dot'));
    const body = element('div', '', 'timeline-body');
    const title = element('div', '', 'timeline-title');
    title.append(element('span', item.title), element('small', item.when || ''));
    body.append(title);
    if (item.summary) body.append(element('p', item.summary, 'timeline-sub'));
    if (item.detail) {
      const details = document.createElement('details');
      details.className = 'timeline-details';
      details.append(element('summary', 'View input and output'), element('pre', item.detail));
      body.append(details);
    }
    row.append(body);
    fragment.append(row);
  }
  root.append(fragment);
  if (items.length > 300) root.prepend(element('p', `Showing the latest 300 of ${items.length} events.`, 'muted'));
}
function journalItem(event, attempt = '') {
  const data = event.data || {};
  const when = timeLabel(event.time);
  const prefix = attempt ? `Attempt ${attempt} · ` : '';
  if (event.type === 'native_tool') {
    const name = data.name || data.tool || 'Native tool';
    const kind = data.kind || 'reported action';
    return {
      id: event.id, category: 'tools', title: prefix + name,
      summary: kind.replaceAll('_', ' ') + (event.parent_id ? ' · related result' : ''),
      when, error: !!data.is_error,
      detail: [data.input && `INPUT\n${data.input}`, data.output && `OUTPUT\n${data.output}`].filter(Boolean).join('\n\n')
    };
  }
  if (event.type === 'evaluation_finished') {
    return { id: event.id, category: 'checks', title: prefix + 'Independent evaluation finished', summary: `Verdict: ${data.verdict || 'not reported'}`, when, detail: '' };
  }
  if (event.type === 'run_started') {
    return { id: event.id, category: 'system', title: prefix + 'Experiment started', summary: data.task || '', when, detail: '' };
  }
  if (event.type === 'run_finished') {
    return { id: event.id, category: 'system', title: prefix + 'Run ended', summary: data.exit_reason || data.verdict || '', when, detail: data.error || '' };
  }
  if (event.type === 'agent_event') {
    const label = data.subtype || data.type || 'Agent update';
    return { id: event.id, category: 'system', title: prefix + 'Agent · ' + String(label).replaceAll('_', ' '), summary: data.model || '', when, detail: '' };
  }
  return { id: event.id, category: 'system', title: prefix + event.type.replaceAll('_', ' '), summary: '', when, detail: '' };
}
async function journal(runID, attempt) {
  if (!runID) return [];
  const response = await fetch('/api/runs/' + encodeURIComponent(runID) + '/events');
  if (!response.ok) return [];
  const text = await response.text();
  return text.split('\n').flatMap(line => {
    if (!line.trim()) return [];
    try { return [journalItem(JSON.parse(line), attempt)]; } catch { return []; }
  });
}
function stepItems(steps) {
  return (steps || []).map((step, index) => ({
    id: String(step.n || index + 1), category: 'tools',
    title: step.tool || 'Agent message',
    summary: step.is_error ? 'Reported error' : `Reported item ${step.n || index + 1}`,
    when: '', error: !!step.is_error,
    detail: [step.input && `INPUT\n${step.input}`, step.output && `OUTPUT\n${step.output}`].filter(Boolean).join('\n\n')
  }));
}
function observedItems(events) {
  return (events || []).map((event, index) => ({
    id: String(event.id || index), category: event.tool ? 'tools' : 'system',
    title: event.tool || event.event || 'Session event',
    summary: event.reason || (event.changes?.length ? `Changed: ${event.changes.join(', ')}` : ''),
    when: timeLabel(event.at), error: !!event.is_error,
    detail: [event.input && `INPUT\n${event.input}`, event.output && `OUTPUT\n${event.output}`, event.change_note].filter(Boolean).join('\n\n')
  }));
}

function renderPatch(patch, { observed = false, changedFiles = [], note = '' } = {}) {
  const root = $('changes');
  clear(root);
  $('change-count').textContent = '';
  $('changes-summary').textContent = observed ? 'Observed window · authorship unverified' : '';
  if (observed) {
    const context = element('div', '', 'context-note');
    context.append(element('strong', 'Changes during the observed session'));
    context.append(element('p', 'Other people or processes may also have edited the project. Untracked file names are listed, but their contents are not saved.'));
    if (note) context.append(element('p', note));
    if (changedFiles.length) context.append(element('p', `Changed files: ${changedFiles.join(', ')}`));
    root.append(context);
  }
  if (!patch || !patch.includes('diff --git ')) {
    root.append(element('p', patch || 'No patch was exported for this run.', patch ? 'plain-patch' : 'empty-panel'));
    return;
  }
  const files = [];
  let file = null;
  for (const line of patch.split('\n')) {
    if (line.startsWith('diff --git ')) {
      const match = line.match(/^diff --git a\/(.*) b\/(.*)$/);
      file = { name: match ? match[2] : line.slice(11), lines: [], adds: 0, removes: 0 };
      files.push(file);
    }
    if (!file) continue;
    file.lines.push(line);
    if (line.startsWith('+') && !line.startsWith('+++')) file.adds++;
    if (line.startsWith('-') && !line.startsWith('---')) file.removes++;
  }
  const additions = files.reduce((sum, item) => sum + item.adds, 0);
  const removals = files.reduce((sum, item) => sum + item.removes, 0);
  $('changes-summary').textContent = `${files.length} file${files.length === 1 ? '' : 's'} · +${additions} −${removals}${observed ? ' · observed' : ''}`;
  $('change-count').textContent = String(files.length);
  const fragment = document.createDocumentFragment();
  let displayedLines = 0;
  files.slice(0, 100).forEach((item, index) => {
    const details = document.createElement('details');
    details.className = 'diff-file';
    details.open = index === 0;
    const summary = document.createElement('summary');
    summary.append(element('span', item.name), element('small', `+${item.adds} −${item.removes}`));
    details.append(summary);
    const lines = element('div', '', 'diff-lines');
    const visibleLines = item.lines.slice(0, Math.min(3000, Math.max(0, 5000 - displayedLines)));
    displayedLines += visibleLines.length;
    for (const line of visibleLines) {
      const kind = line.startsWith('+') && !line.startsWith('+++') ? 'add'
        : line.startsWith('-') && !line.startsWith('---') ? 'remove'
        : line.startsWith('@@') ? 'hunk'
        : line.startsWith('diff --git') || line.startsWith('index ') || line.startsWith('---') || line.startsWith('+++') ? 'meta' : '';
      lines.append(element('div', line || ' ', 'diff-line ' + kind));
    }
    if (item.lines.length > visibleLines.length) lines.append(element('p', 'Additional diff lines are hidden in this preview.', 'muted'));
    details.append(lines);
    fragment.append(details);
  });
  root.append(fragment);
  if (files.length > 100) root.append(element('p', `Showing 100 of ${files.length} changed files.`, 'muted'));
}
function resultCard(title, description, kind = '') {
  const card = element('div', '', 'result-card ' + kind);
  card.append(element('h4', title), element('p', description));
  return card;
}
function addFindings(root, findings) {
  if (!findings?.length) return;
  root.append(element('h4', 'Versioned findings'));
  const list = element('div', '', 'finding-list');
  for (const finding of findings) {
    const card = element('div', '', 'finding');
    card.append(
      element('strong', `${finding.original ? 'Original check' : 'Recheck'} · ${finding.verdict || 'ERROR'}`),
      element('small', `Task ${short(finding.task_version)} · Evaluator ${short(finding.evaluator_version)} · ${dateLabel(finding.created_at)}`)
    );
    if (finding.error) card.append(element('p', finding.error));
    list.append(card);
  }
  root.append(list);
}
function renderRunEvaluation(run, findings) {
  const root = $('evaluation');
  clear(root);
  const check = run.check || {};
  const passed = run.verdict === 'PASS';
  const title = check.ran ? `${run.verdict} · final check exited ${check.exit_code}` : 'No final check completed';
  const description = `Exit reason: ${run.exit_reason || 'not recorded'}. Evaluator: ${run.external_agent?.evaluator || 'not recorded'}.`;
  root.append(resultCard(title, description, check.ran ? (passed ? 'good' : 'bad') : ''));
  if (check.ran) root.append(resultCard('What this result means', 'The configured checker ran on the frozen output. A PASS means that check passed; it does not establish general code quality or prove every requirement was met.'));
  if (run.error) root.append(resultCard('Run error', run.error, 'bad'));
  if (run.external_agent?.error) root.append(resultCard('Agent error', run.external_agent.error, 'bad'));
  if (run.gate) root.append(resultCard('Patch review', `Decision: ${run.gate.decision}.`));
  addFindings(root, findings);
}
function renderJobEvaluation(job) {
  const root = $('evaluation');
  clear(root);
  if (job.state === 'queued') root.append(resultCard(job.attempt ? 'Waiting for another worker' : 'Waiting for a worker', job.error || 'The task is saved in the queue. Evaluation begins after the agent finishes.'));
  else if (job.state === 'running') root.append(resultCard(job.cancel_requested ? 'Stopping the agent' : 'Evaluation pending', job.cancel_requested ? 'The worker has received a cancellation request. Existing evidence will be kept.' : 'The agent is running. APG will check its frozen output in a separate container.'));
  else root.append(resultCard(job.state === 'interrupted' ? 'Run interrupted' : 'No committed result', job.error || 'The worker stopped before a final result was committed.', 'bad'));
}
function renderObservedEvaluation(findings) {
  const root = $('evaluation');
  clear(root);
  root.append(resultCard('Observed session · no controlled verdict', 'APG did not isolate this session or establish who made every change. An optional check assesses frozen files only.'));
  addFindings(root, findings);
}

async function showJob(id) {
  try {
    const job = await api('/api/jobs/' + encodeURIComponent(id));
    if (!sameSelection('job', id)) return;
    if (job.result_committed && job.run_id) return showRun(job.run_id, { type: 'job', id });
    const active = job.state === 'queued' || job.state === 'running';
    const currentEvents = await journal(job.run_id, job.attempt);
    const priorEvents = await Promise.all((job.previous_attempts || []).map((attempt, index) => journal(attempt.run_id, index + 1)));
    if (!sameSelection('job', id)) return;
    const eventItems = [...priorEvents.flat(), ...currentEvents];
    const stage = job.state === 'queued' ? 0 : job.state === 'running'
      ? (currentEvents.some(item => item.category === 'checks') ? 2 : 1) : 3;
    const description = job.state === 'queued'
      ? (job.attempt ? 'The previous worker stopped. This job is waiting for another attempt.' : 'Saved in the queue. A worker will claim this task.')
      : job.state === 'running'
        ? (job.cancel_requested ? 'Cancellation requested. Waiting for the worker to stop.' : 'The worker is running the agent and sending events as they happen.')
        : job.error || 'No final result was committed.';
    showFrame({
      kicker: `CONTROLLED EXPERIMENT · ${short(job.id)}`,
      title: job.task, description, status: job.state, progress: stage, canCancel: active,
      metrics: [
        ['Agent', job.agent === 'codex' ? 'Codex CLI' : 'Claude Code'],
        ['Model', job.model || 'Agent default'],
        ['Attempt', `${job.attempt || 0} / ${job.max_attempts || 3}`],
        ['Worker', job.worker_id || 'Waiting'],
        ['Received events', String(job.event_seq || 0)],
        ['Queued', dateLabel(job.started_at)]
      ]
    });
    $('cancel').onclick = async () => {
      $('cancel').disabled = true;
      try {
        await api('/api/jobs/' + encodeURIComponent(id) + '/cancel', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: '{}' });
        await showJob(id);
        await loadRecords();
      } catch (error) { message('message', error.message, true); }
      finally { $('cancel').disabled = false; }
    };
    setActivity(eventItems);
    renderPatch('', {});
    renderJobEvaluation(job);
  } catch (error) {
    if (sameSelection('job', id)) message('message', `Could not open job: ${error.message}`, true);
  }
}
async function showRun(id, selection = { type: 'run', id }) {
  try {
    const [run, patch, findings] = await Promise.all([
      api('/api/runs/' + encodeURIComponent(id)),
      textOr('/api/runs/' + encodeURIComponent(id) + '/patch', ''),
      api('/api/runs/' + encodeURIComponent(id) + '/evaluations')
    ]);
    if (!sameSelection(selection.type, selection.id)) return;
    const agent = run.external_agent || {};
    const tokenCount = agent.tokens_reported ? Number(agent.input_tokens || 0) + Number(agent.output_tokens || 0) : null;
    showFrame({
      kicker: `CONTROLLED RUN · ${short(run.run_id)}`,
      title: run.task_id,
      description: `${agent.name || 'Agent'} finished with ${run.exit_reason || 'an unreported reason'}. Review its reported actions, saved patch, and independent check below.`,
      status: run.verdict, progress: 4,
      metrics: [
        ['Agent', agent.name || 'Built-in'],
        ['Model', agent.model || (agent.requested_model ? agent.requested_model + ' (requested)' : 'Not reported')],
        ['Reported items', String((run.steps || []).length)],
        ['Tokens', tokenCount === null ? 'Not reported' : tokenCount.toLocaleString()],
        ['Estimated cost', agent.cost_reported ? '$' + Number(agent.estimated_cost_usd || 0).toFixed(3) : 'Not reported'],
        ['Finished', dateLabel(run.ended_at || run.started_at)]
      ]
    });
    const activity = stepItems(run.steps);
    if (run.check?.ran) activity.push({ id: 'final-check', category: 'checks', title: 'Independent final check', summary: `Exit ${run.check.exit_code} · ${run.verdict}`, when: '', detail: '' });
    setActivity(activity);
    renderPatch(patch);
    renderRunEvaluation(run, findings);
  } catch (error) {
    if (sameSelection(selection.type, selection.id)) message('message', `Could not open run: ${error.message}`, true);
  }
}
async function showObserved(id) {
  try {
    const [session, findings] = await Promise.all([
      api('/api/observed/' + encodeURIComponent(id)),
      api('/api/observed/' + encodeURIComponent(id) + '/evaluations')
    ]);
    if (!sameSelection('observed', id)) return;
    const title = session.project?.split('/').filter(Boolean).pop() || session.project || 'Observed project';
    showFrame({
      kicker: `OBSERVED SESSION · ${short(session.session_id)}`,
      title, description: 'Claude Code ran outside APG. The timeline and file changes show what APG captured during this session window.',
      status: session.ended ? 'Ended' : 'Live', progress: null,
      metrics: [
        ['Project', session.project || '—'],
        ['Started', dateLabel(session.started_at)],
        ['Last event', dateLabel(session.last_at)],
        ['Tool results', String((session.events || []).filter(event => event.event === 'PostToolUse' || event.event === 'PostToolUseFailure').length)]
      ]
    });
    setActivity(observedItems(session.events));
    renderPatch(session.patch || '', { observed: true, changedFiles: session.changes || [], note: session.change_note || '' });
    renderObservedEvaluation(findings);
  } catch (error) {
    if (sameSelection('observed', id)) message('observe-message', `Could not open session: ${error.message}`, true);
  }
}
async function startExperiment(event) {
  event.preventDefault();
  const task = $('task').value;
  if (!task) return;
  $('start').disabled = true;
  message('message', 'Saving experiment in the worker queue…');
  try {
    const agent = $('agent').value;
    const job = await api('/api/jobs', {
      method: 'POST', headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ task, agent, model: $('model').value.trim(), max_cost: agent === 'codex' ? 0 : Number($('cost').value) })
    });
    message('message', 'Experiment queued. Its status and activity are shown on the right.');
    await loadRecords();
    openRecord('job', job.id);
  } catch (error) { message('message', error.message, true); }
  finally { $('start').disabled = false; }
}
async function connectProject(event) {
  event.preventDefault();
  const project = $('project').value.trim();
  if (!project) return message('observe-message', 'Enter an absolute project folder.', true);
  $('connect').disabled = true;
  message('observe-message', 'Connecting project…');
  try {
    await api('/api/observed/attach', { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ project }) });
    message('observe-message', 'Connected. Start a new Claude Code session in that folder.');
    await loadRecords();
  } catch (error) { message('observe-message', error.message, true); }
  finally { $('connect').disabled = false; }
}
async function refresh() {
  if (state.refreshing) return;
  state.refreshing = true;
  try {
    await loadRecords();
    if (state.selected?.type === 'job') await showJob(state.selected.id);
    if (state.selected?.type === 'observed') await showObserved(state.selected.id);
  } finally { state.refreshing = false; }
}

for (const button of document.querySelectorAll('[data-mode]')) button.onclick = () => setMode(button.dataset.mode);
for (const button of document.querySelectorAll('[data-filter]')) button.onclick = () => setFilter(button.dataset.filter);
for (const button of document.querySelectorAll('[data-activity-filter]')) button.onclick = () => setActivityFilter(button.dataset.activityFilter);
for (const button of document.querySelectorAll('[data-tab]')) button.onclick = () => setTab(button.dataset.tab);
$('task').onchange = updateTaskHelp;
$('agent').onchange = () => { $('cost-field').hidden = $('agent').value === 'codex'; };
$('record-search').oninput = renderRecords;
$('experiment-form').onsubmit = startExperiment;
$('observe-form').onsubmit = connectProject;
setMode('experiment');
setTab('activity');
Promise.all([loadTasks(), loadRecords()]);
setInterval(refresh, 3000);
