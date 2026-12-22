// Runs before the first paint, even on a full WebView navigation. Tab-scoped,
// never a shared cookie. An explicit client=web exits preview mode.
export const androidBootstrap = `(function(){
 const client=new URLSearchParams(location.search).get("client");
 let app=/HENU-Kit-Android/i.test(navigator.userAgent)||client==="android";
 try {
   if(client==="web") sessionStorage.removeItem("henukit.android");
   if(client==="android")sessionStorage.setItem("henukit.android","1");
   app=app||sessionStorage.getItem("henukit.android")==="1";
 } catch {}
 if(app)document.documentElement.dataset.android="true";
})();`;
