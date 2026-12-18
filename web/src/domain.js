import { render } from './screens/dev-overview.js';
import { createStore } from './core/store.js';
export const title = '开发工作台';
export const navigation = [];
export const pages = [['dev-overview', async (el, ctx) => {
  const store = createStore();
  const reply = await ctx.api.snapshot('', { signal: ctx.signal });
  if (ctx.signal.aborted) return;
  if (reply.ok) store.init(reply.data);
  render(el, { ...ctx, store });
}]];
