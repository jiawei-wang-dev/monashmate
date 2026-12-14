"use client";

import {useCallback, useEffect, useLayoutEffect, useRef, useState} from "react";
import {
  askQuestion, checkHealth, conversationPage, deleteSession, forgetMemory, listSessions,
  myMemories, rememberForMe, submitFeedback, submitImplicitFeedback,
  type ChatResult, type DeptRoute, type SessionSummary, type User, type UserMemoryItem
} from "@/lib/api";
import {departmentLabel} from "@/lib/department-label";
import {Campus, Mark} from "./Campus";
import {CitedText, Sources, type Selection} from "./Sources";
import Icon, { type IconName } from "./Icon";
import s from "./Chat.module.css";

interface Message {
  role:"user"|"assistant";
  content:string;
  citations?:ChatResult["citations"];
  error?:boolean;
  query?:string;
  rated?:"up"|"down";
  route?:DeptRoute|null;
  meta?:Pick<ChatResult,"confidence"|"intent_type"|"verification"|"retrieved_count">;
}
const narrowScreen="(max-width: 780px)";
const replay=process.env.NEXT_PUBLIC_MM_REPLAY==="true";
const examples:[IconName,string,string][]=[
  ["cap","Graduate research","How do I prepare for a graduate research milestone?"],
  ["building","Accommodation","What should I do before moving out of residence?"],
  ["heart","Student support","How do I book student counselling?"],
  ["life","Campus safety","Who should I contact in a campus emergency?"]
];
const makeSessionId=()=>globalThis.crypto?.randomUUID?.()??Date.now().toString();
const narrow=()=>window.matchMedia(narrowScreen).matches;

function Waiting(){
  const [seconds,setSeconds]=useState(0);
  useEffect(()=>{
    const timer=setInterval(()=>setSeconds(v=>v+1),1000);
    return ()=>clearInterval(timer);
  },[]);
  return <div className={s.waiting} role="status"><i/><i/><i/>
    {seconds>=8?"Still waiting for the campus service…":"Checking policy sources…"}
    <span aria-hidden="true">{seconds}s</span></div>;
}

export default function Chat({user,onLogout}:{user:User;onLogout:()=>void}){
  const [messages,setMessages]=useState<Message[]>([]);
  const [input,setInput]=useState("");
  const [busy,setBusy]=useState(false);
  const [online,setOnline]=useState<boolean|null>(null);
  const [sessionId,setSessionId]=useState<string|null>(null);
  const [sessions,setSessions]=useState<SessionSummary[]>([]);
  const [sessionsError,setSessionsError]=useState(false);
  const [search,setSearch]=useState("");
  const [sidebarOpen,setSidebarOpen]=useState(()=>typeof window==="undefined"||!narrow());
  const [compact,setCompact]=useState(()=>typeof window!=="undefined"&&narrow());
  const [olderCursor,setOlderCursor]=useState(0);
  const [loadingOlder,setLoadingOlder]=useState(false);
  const [loadingSession,setLoadingSession]=useState(false);
  const [notice,setNotice]=useState("");
  const [selection,setSelection]=useState<Selection|null>(null);
  const [showAll,setShowAll]=useState(false);
  const [modal,setModal]=useState<"memory"|"delete"|"guide"|null>(null);
  const [deleteId,setDeleteId]=useState("");
  const [memories,setMemories]=useState<UserMemoryItem[]>([]);
  const [memoryKey,setMemoryKey]=useState("answer_style");
  const [memoryValue,setMemoryValue]=useState("Concise answers with bullet points");
  const [pending,setPending]=useState(false);
  const [modalError,setModalError]=useState("");
  const [copied,setCopied]=useState<Message|null>(null);
  const listRef=useRef<HTMLDivElement>(null);
  const searchRef=useRef<HTMLInputElement>(null);
  const dialog=useRef<HTMLDialogElement>(null);
  const dismissRef=useRef<HTMLButtonElement>(null);
  const menuRef=useRef<HTMLButtonElement>(null);
  const field=useRef<HTMLTextAreaElement>(null);
  const conversationRequest=useRef(0);
  const sessionListRequest=useRef(0);
  const controller=useRef<AbortController|null>(null);
  const previousHeight=useRef<number|null>(null);
  const latestUnratedRef=useRef<{session_id:string;query:string;answer:string}|null>(null);

  const refresh=useCallback(async()=>{
    const seq=++sessionListRequest.current;
    try{
      const data=await listSessions();
      if(seq===sessionListRequest.current){setSessions(data??[]);setSessionsError(false)}
    }catch{if(seq===sessionListRequest.current)setSessionsError(true)}
  },[]);
  useEffect(()=>{
    void checkHealth().then(setOnline);
    void refresh();
    return ()=>{controller.current?.abort()};
  },[refresh]);
  useEffect(()=>()=>{
    const item=latestUnratedRef.current;
    if(item?.session_id!==sessionId)return;
    latestUnratedRef.current=null;
    submitImplicitFeedback({...item,signal:"abandon"}).catch(()=>undefined);
  },[sessionId]);
  useLayoutEffect(()=>{
    const list=listRef.current;
    if(!list)return;
    if(previousHeight.current!==null){
      list.scrollTop+=list.scrollHeight-previousHeight.current;
      previousHeight.current=null;
    }else list.scrollTop=list.scrollHeight;
  },[messages,busy]);
  useLayoutEffect(()=>{
    const el=field.current;
    if(el){el.style.height="auto";el.style.height=Math.min(165,el.scrollHeight)+"px"}
  },[input,messages.length]);
  useEffect(()=>{
    const media=window.matchMedia(narrowScreen);
    const resize=()=>{setCompact(media.matches);setSidebarOpen(!media.matches)};
    function keys(event:KeyboardEvent){
      if(modal||selection)return;
      if(event.key==="Escape"&&event.target===searchRef.current&&searchRef.current?.value){
        event.preventDefault();
        setSearch("");
        return;
      }
      if(event.key==="Escape"&&media.matches&&sidebarOpen){
        setSidebarOpen(false);requestAnimationFrame(()=>menuRef.current?.focus());
      }
      if((event.metaKey||event.ctrlKey)&&event.key.toLowerCase()==="k"){
        event.preventDefault();setSidebarOpen(true);
        requestAnimationFrame(()=>searchRef.current?.focus());
      }
    }
    media.addEventListener("change",resize);document.addEventListener("keydown",keys,true);
    return ()=>{media.removeEventListener("change",resize);document.removeEventListener("keydown",keys,true)};
  },[modal,selection,sidebarOpen]);
  useEffect(()=>{
    if(compact&&sidebarOpen&&document.activeElement!==searchRef.current)dismissRef.current?.focus();
  },[compact,sidebarOpen]);
  useEffect(()=>{
    if(modal){setModalError("");dialog.current?.showModal()}
    else dialog.current?.close();
  },[modal]);

  // History, fresh conversations and responses share one sequence. A late
  // reply cannot write into a new thread, even if transport ignores abort.
  function supersede(){
    controller.current?.abort();
    setSelection(null); setCopied(null); setBusy(false); setLoadingSession(false); setLoadingOlder(false);
    previousHeight.current=null;
    return ++conversationRequest.current;
  }
  function startNewChat(){
    supersede();setOlderCursor(0);setNotice("");setSessionId(makeSessionId());
    setMessages([]);setInput("");setSearch("");
    if(narrow())setSidebarOpen(false);
    requestAnimationFrame(()=>field.current?.focus());
  }
  async function loadSession(sid:string){
    const version=supersede();
    if(narrow())setSidebarOpen(false);
    setLoadingSession(true);setNotice("");
    try{
      const page=await conversationPage(sid);
      if(version!==conversationRequest.current)return;
      setSessionId(sid);setInput("");
      setOlderCursor(page.has_more?page.next_before:0);
      setNotice("History is kept for "+Math.round(page.retention_seconds/3600)+" hours after activity, up to "+page.max_messages+" messages.");
      setMessages(page.messages??[]);
    }catch{if(version===conversationRequest.current)setNotice("Could not open this conversation. Please try again.")}
    finally{if(version===conversationRequest.current)setLoadingSession(false)}
  }
  async function loadOlder(){
    if(!sessionId||!olderCursor||loadingOlder)return;
    const version=conversationRequest.current;
    setLoadingOlder(true);
    try{
      const page=await conversationPage(sessionId,olderCursor);
      if(version!==conversationRequest.current)return;
      previousHeight.current=listRef.current?.scrollHeight??null;
      setOlderCursor(page.has_more?page.next_before:0);
      setMessages(current=>[...page.messages,...current]);
    }catch{if(version===conversationRequest.current)setNotice("Could not load earlier messages.")}
    finally{if(version===conversationRequest.current)setLoadingOlder(false)}
  }
  async function send(forced?:string,retry?:Message){
    const query=(forced??input).trim();
    if(!query||busy||loadingSession)return;
    const version=supersede();
    const sid=sessionId??makeSessionId();
    const active=new AbortController();
    controller.current=active;
    setMessages(m=>retry && m.at(-1)===retry
      ? m.slice(0,-1)
      : [...m,{role:"user",content:query}]);
    setInput("");setBusy(true);setNotice("");
    try{
      const r=await askQuestion({query,session_id:sid,dept_ids:null},active.signal);
      if(version!==conversationRequest.current)return;
      const finalSid=r.session_id||sid;
      setSessionId(finalSid);
      setMessages(m=>[...m,{role:"assistant",content:r.answer,citations:r.citations,query,route:r.route,
        meta:{confidence:r.confidence,intent_type:r.intent_type,verification:r.verification,retrieved_count:r.retrieved_count}}]);
      latestUnratedRef.current={session_id:finalSid,query,answer:r.answer};
      void refresh();
    }catch(error){
      if(version!==conversationRequest.current)return;
      setMessages(m=>[...m,{role:"assistant",query,error:true,content:error instanceof Error?error.message:"Could not send your question."}]);
    }finally{
      if(version===conversationRequest.current){controller.current=null;setBusy(false)}
    }
  }
  async function rate(message:Message,signal:"up"|"down"){
    if(!message.query||message.rated||!sessionId)return;
    const next={...message,rated:signal};
    setMessages(rows=>rows.map(row=>row===message?next:row));
    const version=conversationRequest.current;
    try{
      await submitFeedback({session_id:sessionId,query:message.query,answer:message.content,signal});
      if(latestUnratedRef.current?.query===message.query&&latestUnratedRef.current.session_id===sessionId)latestUnratedRef.current=null;
    }catch{
      setMessages(rows=>rows.map(row=>row===next?message:row));
      if(version===conversationRequest.current)setNotice("Feedback could not be saved.");
    }
  }
  async function copyAnswer(m:Message){
    try{await navigator.clipboard.writeText(m.content);setCopied(m)}
    catch{setNotice("Unable to copy. Select the text to copy it manually.");return}
    if(sessionId&&m.query)submitImplicitFeedback({session_id:sessionId,signal:"copy",query:m.query,answer:m.content}).catch(()=>undefined);
  }
  async function manage(action:()=>Promise<void>){
    setPending(true);setModalError("");
    try{await action()}catch(e){setModalError(e instanceof Error?e.message:"Please try again.")}
    finally{setPending(false)}
  }
  async function loadMemories(){setMemories(await myMemories()??[])}
  const englishPreview=process.env.NEXT_PUBLIC_MONASHMATE_DEMO==="true";
  const available=englishPreview&&!showAll?sessions.filter(row=>!/\p{Script=Han}/u.test(row.title??"")):sessions;
  const visible=available.filter(row=>row.title?.toLowerCase().includes(search.trim().toLowerCase())||!search.trim());
  const hasHidden=englishPreview&&sessions.some(row=>/\p{Script=Han}/u.test(row.title??""));
  const home=messages.length===0&&!loadingSession;
  const current=sessions.find(row=>row.session_id===sessionId);
  const closeSources=useCallback(()=>setSelection(null),[]);
  const composer=<footer className={s.composer}>
    <div className={s.editor}>
      <textarea ref={field} value={input} rows={1} aria-label="Ask MonashMate"
        placeholder="Ask about a campus policy, process or deadline…"
        onChange={event=>setInput(event.target.value)}
        onKeyDown={event=>{
          if(event.key==="Enter"&&!event.shiftKey&&!event.nativeEvent.isComposing){
            event.preventDefault();void send();
          }
        }}/>
      <div className={s.toolbar}>
        <button className={s.guide} onClick={()=>setModal("guide")}><Icon name="book" size={17}/>Campus policies<Icon name="info" size={14}/></button>
        <span className={s.keyHint}>Shift + Enter for a new line</span>
        {busy?<button className={s.submit} aria-label="Stop waiting" onClick={()=>{
          supersede();setNotice(input?"Stopped waiting. Your draft was kept.":"Stopped waiting. Your last question is ready to edit.");
          if(!input)setInput(messages.at(-1)?.content??"");
        }}><span/></button>:<button aria-label="Send question" className={s.submit} disabled={!input.trim()||loadingSession} onClick={()=>void send()}><Icon name="up" size={21}/></button>}
      </div>
    </div>
  </footer>;

  return <div className={s.app}>
    {sidebarOpen&&<button className={s.overlay} tabIndex={-1} aria-label="Close conversations" onClick={()=>setSidebarOpen(false)}/>}
    <aside id="conversations" className={s.sidebar} inert={!sidebarOpen}>
      <div className={s.sideInner}>
        <div className={s.brand}><Mark/>MonashMate<button className={s.onlyMobile} ref={dismissRef} aria-label="Dismiss sidebar" onClick={()=>setSidebarOpen(false)}><Icon name="close"/></button></div>
        <button className={s.newChat} onClick={startNewChat}><Icon name="plus"/>New conversation</button>
        <div className={s.search}><Icon name="search" size={17}/>
          <input ref={searchRef} aria-label="Search conversations" placeholder="Search conversations" value={search} onChange={e=>setSearch(e.target.value)}/>
          {search?<button aria-label="Clear search" onClick={()=>setSearch("")}><Icon name="close" size={16}/></button>:<kbd>⌘ K</kbd>}
        </div>
        <div className={s.recentTitle}>Recent conversations</div>
        <nav className={s.history} aria-label="Conversation history">
          {sessionsError?<button className={s.soft} onClick={refresh}>Retry loading history</button>:
          !visible.length?<p>{search?"No matching conversations.":"Your conversations will appear here."}</p>:
          visible.map(row=><div key={row.session_id} className={s.row} data-active={sessionId===row.session_id}>
            <button title={row.title} onClick={()=>void loadSession(row.session_id)}><Icon name="chat" size={16}/><span>{row.title||"Untitled conversation"}</span></button>
            <button title="Delete conversation" aria-label={"Delete "+row.title} onClick={()=>{setDeleteId(row.session_id);setModal("delete")}}><Icon name="trash" size={15}/></button>
          </div>)}
          {hasHidden&&<button className={s.soft} onClick={()=>setShowAll(v=>!v)}>{showAll?"Show English preview history":"Show all past conversations"}</button>}
        </nav>
        <button className={s.prefs} onClick={()=>{if(narrow())setSidebarOpen(false);setModal("memory");void manage(loadMemories)}}><Icon name="memory"/>My preferences<Icon name="arrow" size={16}/></button>
        <div className={s.profile}><span>{user.name.slice(0,1)}</span><div><b>{user.name}</b><small>Student</small></div>
          <button title="Sign out" aria-label="Sign out" onClick={onLogout}><Icon name="logout"/></button>
        </div>
      </div>
    </aside>
    <section className={s.main} inert={compact&&sidebarOpen}>
      <header className={s.top}>
        <button ref={menuRef} aria-label="Conversations" aria-controls="conversations" aria-expanded={sidebarOpen} onClick={()=>setSidebarOpen(v=>!v)}><Icon name="panel" size={20}/></button>
        <span>{home?"Campus assistant":current?.title||"Campus assistant"}</span>
        <button className={s.health} data-up={online} onClick={()=>setModal("guide")}><i/>{replay?"Local samples":online===null?"Connecting":online?"Connected":"Service unavailable"}</button>
        <button className={s.onlyMobile} aria-label="Start fresh" onClick={startNewChat}><Icon name="plus" size={20}/></button>
      </header>
      <main ref={listRef} className={home?s.home:s.thread}>
        {home?<div className={s.landing}>
          <div className={s.illustration}><Campus/></div>
          <h1>How can we help you <em>today?</em></h1>
          <p>Ask about campus life, deadlines and policies. Check the source as you go.</p>
          {notice&&<p role="status">{notice}</p>}
          {composer}
          <div className={s.topics}>{examples.map(([icon,label,q])=><button key={q} onClick={()=>void send(q)}>
            <span><Icon name={icon} size={19}/></span><div><b>{label}</b>{q}</div><Icon name="rightUp" size={17}/>
          </button>)}</div>
        </div>:<div className={s.stream}>
          {notice&&<p className={s.notice} role="status">{notice}</p>}
          {loadingSession?<p role="status">Opening conversation…</p>:<>
            {olderCursor>0&&<button className={s.outline} disabled={loadingOlder||busy} onClick={()=>void loadOlder()}>Load earlier messages</button>}
            {messages.map((m,i)=>{
              if(m.role==="user")return <article key={i} className={s.question}>{m.content}</article>;
              if(m.error)return <article key={i} className={s.failure} role="alert"><b>Could not get an answer</b><p>{m.content}</p><button disabled={busy} onClick={()=>void send(m.query,m)}><Icon name="refresh" size={15}/>Try again</button></article>;
              const cites=m.citations??[];
              const open=(index:number,line?:string)=>setSelection({citations:cites,index,answer:m.content,line});
              return <article key={i} className={s.answer}>
                <div className={s.byline}><Mark width="25" height="25"/>MonashMate
                  {m.meta&&<span data-pass={m.meta.verification?.passed}><Icon name="shield" size={14}/>{m.meta.verification?.passed?"Verified":"Review needed"}</span>}
                </div>
                <div className={s.prose}><CitedText answer={m.content} citations={cites} open={open}/></div>
                {!!cites.length&&<button className={s.sources} aria-expanded={selection?.citations===cites} onClick={()=>selection?.citations===cites?closeSources():open(0)}>
                  <Icon name="file" size={19}/><span>View {cites.length} policy source{cites.length===1?"":"s"}<small>{cites[0].doc_title||cites[0].doc_id}</small></span><Icon name="arrow"/>
                </button>}
                {m.meta&&<details className={s.details}><summary>Answer details</summary>
                  <div>Retrieved {m.meta.retrieved_count} sources · {m.meta.intent_type} · Confidence {Math.round((m.meta.confidence??0)*100)}% · Verification {Math.round((m.meta.verification?.score??0)*100)}%</div>
                  {m.route?.dept_ids?.length?<div>Department · {m.route.dept_ids.map((id,j)=>departmentLabel(id,m.route?.dept_names?.[j])).join(", ")}</div>:null}
                </details>}
                {m.query&&<div className={s.feedback}>
                  <button onClick={()=>void copyAnswer(m)}><Icon name={copied===m?"check":"copy"} size={15}/>{copied===m?"Copied":"Copy"}</button>
                  <button aria-pressed={m.rated==="up"} disabled={!!m.rated} onClick={()=>void rate(m,"up")}>Helpful</button>
                  <button aria-pressed={m.rated==="down"} disabled={!!m.rated} onClick={()=>void rate(m,"down")}>Needs improvement</button>
                </div>}
              </article>;
            })}
            {busy&&<Waiting/>}
          </>}
        </div>}
      </main>
      {!home&&composer}
    </section>
    {selection&&<Sources selection={selection} onChange={setSelection} close={closeSources}/>}
    <dialog className={s.modal} ref={dialog} aria-labelledby="modal-title" onCancel={()=>setModal(null)}>
      <header><h2 id="modal-title">{modal==="memory"?"My preferences":modal==="delete"?"Delete conversation?":"Campus policies"}</h2><button aria-label="Close" onClick={()=>setModal(null)}><Icon name="close"/></button></header>
      {modal==="memory"?<>
        <p>Save preferences for future conversations. Keep passwords, identity numbers and contact details out.</p>
        <label>Preference name<input value={memoryKey} onChange={e=>setMemoryKey(e.target.value)}/></label>
        <label>Preference value<textarea value={memoryValue} onChange={e=>setMemoryValue(e.target.value)}/></label>
        <button className={s.newChat} disabled={pending||!memoryKey.trim()||!memoryValue.trim()} onClick={()=>void manage(async()=>{
          await rememberForMe({key:memoryKey.trim(),value:memoryValue.trim(),category:"preference",consent:true});
          await loadMemories();
        })}>Save preference</button>
        {memories.map(item=><div className={s.saved} key={item._id}><div><b>{item.key}</b><p>{String(item.value)}</p><small>{item.category} · revision {item.revision??1}</small></div>
          <button disabled={pending} onClick={()=>void manage(async()=>{await forgetMemory(item._id);await loadMemories()})}>Remove</button></div>)}
        {!memories.length&&!pending&&<p>No saved preferences yet.</p>}
      </>:modal==="delete"?<>
        <p>This will remove the conversation and its messages from your history. This cannot be undone.</p>
        <button className={s.destructive} disabled={pending} onClick={()=>void manage(async()=>{
          await deleteSession(deleteId);
          setSessions(rows=>rows.filter(row=>row.session_id!==deleteId));
          if(deleteId===sessionId)startNewChat();
          setModal(null);void refresh();
        })}>Delete conversation</button>
      </>:<>
        {replay&&<p><b>Local samples only.</b> These fictional examples demonstrate the interface. No model or university service is connected.</p>}
        <p>Ask one question at a time. Include your campus and year when they matter.</p>
        <p>Select a numbered reference to compare the answer with its policy excerpt. Follow the title to the university website when a public link is available.</p>
        <p>Check current dates and eligibility with the responsible department before making a decision.</p>
        {online===false&&<button className={s.outline} onClick={()=>void checkHealth().then(setOnline)}>Check connection</button>}
      </>}
      {modalError&&<p role="alert">{modalError}</p>}
    </dialog>
  </div>;
}
