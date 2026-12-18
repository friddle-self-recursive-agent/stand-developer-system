import '../styles/base.css';
import './library/bootstrap.scss';
import './library/theme.css';
import '../styles/components.css';
import '../styles/screens.css';
import '../styles/chat.css';
import '../styles/theme-dsh.css';
import '../styles/console-workspace.css';
import '../styles/stand.css';
import { createApi, setSSOConfigured } from './core/api.js';
import { ensureLocale, t } from './core/i18n.js';
import { parseHash, matchSegs } from './core/router.js';
import { pages, title, navigation } from './domain.js';

const root = document.querySelector('#screen');
const status = document.querySelector('#status');
const nav = document.querySelector('#navigation');
const report = text => { status.hidden = !text; status.textContent = text; };
const api = createApi();
setSSOConfigured(true);
let config;
let active;
const router = { go, current: null };
const match = path => pages.find(([pattern]) => matchSegs(pattern, parseHash(path)));
function go(path) {
  const route = path.replace(/^#?\/?/, '');
  if (match(route)) {
    if (location.hash === '#/' + route) draw();
    else location.hash = '#/' + route;
    return;
  }
  const peer = route.startsWith('dev-overview') ? config.links.developer
    : route.startsWith('devops-') || route === 'deploy-status' ? config.links.deploy
    : /^user(\/|$)/.test(route) ? config.links.user : null;
  const url = peer || config.links.core;
  if (url) location.assign(url + '/#/' + route);
  else report(t('未配置目标工作台地址') + ' · #/' + route);
}

async function draw() {
  const path = location.hash.slice(1).replace(/^\//, '') || pages[0][0];
  const page = match(path);
  active?.abort();
  active = new AbortController();
  const { signal } = active;
  const el = document.createElement('div');
  root.replaceChildren(el);
  if (!page) {
    el.textContent = t('当前页面由其他工作台提供');
    const link = document.createElement('a');
    link.href = '#/' + pages[0][0];
    link.textContent = t('返回首页');
    el.append(' ', link);
    go(path);
    return;
  }
  const [pattern, render] = page;
  const params = matchSegs(pattern, parseHash(path));
  router.current = { route: pattern.split('/')[0], pattern, params, signal };
  for (const item of nav.children) {
    if (item.dataset.routes.split(' ').includes(pattern)) item.setAttribute('aria-current', 'page');
    else item.removeAttribute('aria-current');
  }
  report(config.coreConfigured ? '' : t('未连接共享 Core 服务，运行数据和会话暂不可用'));
  try {
    await render(el, { ...router.current, el, go, router, api });
  } catch {
    if (!signal.aborted) report(t('页面加载失败'));
  }
}

async function boot() {
  document.documentElement.dataset.ccTheme = document.body.dataset.theme =
    localStorage.getItem('cc.theme') || (matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light');
  await ensureLocale();
  document.title = document.querySelector('#name').textContent = t(title);
  if (!navigation.length) nav.parentElement.remove();
  const reply = await fetch('/stand.json');
  if (!reply.ok) throw Error();
  config = await reply.json();
  for (const [label, ...routes] of navigation) {
    const a = document.createElement('a');
    a.href = '#/' + routes[0];
    a.dataset.routes = routes.join(' ');
    a.textContent = t(label);
    nav.append(a);
  }
  document.addEventListener('click', event => {
    if (event.defaultPrevented || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
    const link = event.target.closest('[data-go],a[href^="#/"]');
    if (!link || link.target === '_blank') return;
    event.preventDefault();
    go(link.dataset.go || link.getAttribute('href'));
  });
  document.addEventListener('keydown', event => {
    const item = event.target.closest('[data-go][role="link"], [data-go][role="button"]');
    if (item && !item.matches('button,a') && (event.key === 'Enter' || event.key === ' ')) {
      event.preventDefault();
      item.click();
    }
  });
  window.addEventListener('hashchange', draw);
  await draw();
}
boot().catch(() => report(t('工作台启动失败')));
