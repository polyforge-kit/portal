const state = { data: null, projectId: null };
const $ = (selector) => document.querySelector(selector);
const escapeHTML = (value) => String(value ?? "").replace(/[&<>'"]/g, (char) => ({'&':'&amp;','<':'&lt;','>':'&gt;',"'":'&#39;','"':'&quot;'}[char]));
const fmtTime = (value) => value ? new Intl.DateTimeFormat('zh-CN', { dateStyle: 'medium', timeStyle: 'medium' }).format(new Date(value)) : 'unknown';
const tag = (value) => `<span class="tag ${escapeHTML(value)}">${escapeHTML(value)}</span>`;

async function load(projectId = null) {
  state.projectId = projectId;
  $('#error-panel').hidden = true;
  const path = projectId ? `/api/v1/projects/${encodeURIComponent(projectId)}` : '/api/v1/overview';
  try {
    const response = await fetch(path, { headers: { Accept: 'application/json' }, cache: 'no-store' });
    const body = await response.json();
    if (!response.ok) throw new Error(body.error?.message || `HTTP ${response.status}`);
    state.data = body;
    render(body);
  } catch (error) {
    $('#error-text').textContent = error.message;
    $('#error-panel').hidden = false;
  }
}

function render(data) {
  const status = data.report.overall_status;
  $('#overall').textContent = status;
  $('#overall').dataset.status = status;
  $('#scope-label').textContent = `${data.report.scope.toUpperCase()} / ${data.report.termination.toUpperCase()}`;
  $('#observed').textContent = `OBSERVED ${fmtTime(data.report.observed_at)}`;
  renderSources(data.sources);
  renderProjects(data.projects);
  renderTeam(data.team);
  renderEvidence(data.evidence, data.unknowns, data.conflicts);
  const detail = $('#detail');
  detail.hidden = data.report.scope !== 'project';
  if (!detail.hidden && data.projects[0]) renderDetail(data.projects[0]);
}

function renderSources(sources) {
  $('#sources').classList.remove('skeleton');
  $('#sources').innerHTML = sources.map((source) => `<article class="source-card">
    <h3>${escapeHTML(source.source_id)}</h3>${tag(source.status)} ${source.truncated ? tag('truncated') : ''} ${source.stale ? tag('stale') : ''}
    <p class="fine">source update<br>${fmtTime(source.latest_source_updated_at)}</p>
    <time>observed ${fmtTime(source.observed_at)}</time>
    ${source.error_code ? `<p class="fine">${escapeHTML(source.error_code)}</p>` : ''}
  </article>`).join('');
}

function renderProjects(projects) {
  $('#projects').classList.remove('skeleton');
  $('#projects').innerHTML = projects.length ? projects.map((project) => `<article class="project-row">
    <div><h3>${escapeHTML(project.identity.name || project.project_id)}</h3><p class="fine">${escapeHTML(project.project_id)} · ${escapeHTML(project.identity.pm_project_key)}</p></div>
    <div class="metric"><strong>${project.work.total.value ?? 'unknown'}</strong><span>work items · ${escapeHTML(project.work.total.quality)}</span></div>
    <div class="metric"><strong>${project.git.dirty === true ? 'DIRTY' : project.git.dirty === false ? 'CLEAN' : 'UNKNOWN'}</strong><span>${escapeHTML(project.git.branch || 'detached')}</span></div>
    <button data-project="${escapeHTML(project.project_id)}">展开</button>
  </article>`).join('') : '<p class="empty">inventory 中没有项目。</p>';
}

function renderTeam(team) {
  const agents = team.agents.items.map((agent) => `<div class="signal"><strong>${escapeHTML(agent.agent_id)}</strong> ${tag(team.agents.quality)}<p>${escapeHTML(agent.last_msg_type || '尚无消息')}</p><span class="fine">forward ${agent.has_forward} · waking ${agent.waking} · ${agent.last_msg_ts ? fmtTime(agent.last_msg_ts) : 'unknown time'}</span></div>`).join('');
  const blockers = team.blockers.items.map((item) => `<div class="signal"><strong>${escapeHTML(item.from)} / ${escapeHTML(item.type)}</strong> ${tag(team.blockers.quality)}<p>${escapeHTML(item.body)}</p><span class="fine">${escapeHTML(item.channel)} · ${fmtTime(item.ts)}</span></div>`).join('');
  $('#team').innerHTML = `<h3>Agents</h3>${agents || `<p class="empty">${escapeHTML(team.agents.reason || '没有 agent 自述')}</p>`}<h3>Blocker reports</h3>${blockers || `<p class="empty">${escapeHTML(team.blockers.reason || '没有显式问题 / 待裁决')}</p>`}`;
}

function renderDetail(project) {
  $('#detail-title').textContent = project.identity.name || project.project_id;
  const statuses = Object.entries(project.work.by_status).map(([name, count]) => `<span>${escapeHTML(name)} ${count}</span>`).join('') || '<span>unknown</span>';
  const jobs = (label, list) => `<div class="panel"><h3>${label}</h3>${tag(list.has_more ? 'truncated' : 'verified')}${list.items.map((job) => `<div class="job"><strong>${escapeHTML(job.job_id)}</strong><br>${escapeHTML(job.state)} / ${escapeHTML(job.stage)}<br>${fmtTime(job.updated_at)}</div>`).join('') || '<p class="empty">没有可关联记录</p>'}</div>`;
  $('#detail-body').innerHTML = `<div class="detail-grid">
    <div class="panel wide"><h3>Work / assignee</h3><div class="status-counts">${statuses}</div><p class="fine">owner ref ${escapeHTML(project.owner.inventory_ref)}<br>PM owner ${escapeHTML(project.owner.account_id || 'unknown')}</p>${project.assignees.map((a) => `<p>${escapeHTML(a.account_id)} · ${a.assigned_issue_count}</p>`).join('')}</div>
    <div class="panel"><h3>Git witness</h3>${tag(project.git.quality)}<p class="fine">HEAD ${escapeHTML(project.git.head || 'unknown')}<br>branch ${escapeHTML(project.git.branch || 'detached')}<br>dirty ${String(project.git.dirty)}<br>${escapeHTML(project.git.recent_commit?.subject || '')}</p></div>
    ${jobs('Build', project.delivery.build)}${jobs('Publish', project.delivery.publish)}${jobs('Test', project.delivery.test)}
  </div>`;
}

function renderEvidence(evidence, unknowns, conflicts) {
  $('#evidence-list').innerHTML = evidence.slice(0, 80).map((item) => `<li><strong>${escapeHTML(item.evidence_id)}</strong> ${tag(item.quality)}<br>${escapeHTML(item.category)} · ${escapeHTML(item.ref || item.entity_id)}</li>`).join('') || '<li>没有当前证据。</li>';
  $('#unknown-list').innerHTML = unknowns.map((item) => `<li><strong>${escapeHTML(item.field)}</strong><br>${escapeHTML(item.source_id)} · ${escapeHTML(item.reason)}</li>`).concat(conflicts.map((item) => `<li><strong>CONFLICT · ${escapeHTML(item.field)}</strong><br>${escapeHTML(item.reason)}</li>`)).join('') || '<li>没有已记录 unknown / conflict。</li>';
}

document.addEventListener('click', (event) => {
  const project = event.target.closest('[data-project]');
  if (project) load(project.dataset.project);
  const action = event.target.closest('[data-action]')?.dataset.action;
  if (action === 'portfolio') load(null);
  if (action === 'refresh') load(state.projectId);
});
load();
