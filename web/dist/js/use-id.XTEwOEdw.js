import{C as e,O as t,Tt as n}from"./runtime-core.esm-bundler.4MMZvS9H.js";import{gt as r,m as i,o as a,yt as o}from"./style.BUb9Lua9.js";var s={prefix:Math.floor(Math.random()*1e4),current:0},c=Symbol(`elIdInjection`),l=()=>e()?t(c,s):s,u=e=>{let t=l();!o&&t===s&&i(`IdInjection`,`Looks like you are using server rendering, you must provide a id provider to ensure the hydration process to be succeed
usage: app.provide(ID_INJECTION_KEY, {
  prefix: number,
  current: number,
})`);let c=a();return r(()=>n(e)||`${c.value}-id-${t.prefix}-${t.current++}`)};export{l as n,u as t};