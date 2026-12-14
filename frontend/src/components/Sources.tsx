"use client";

import { useEffect, useRef, useState } from "react";
import type { Citation } from "@/lib/api";
import { departmentLabel } from "@/lib/department-label";
import Icon from "./Icon";
import s from "./Chat.module.css";

export type Selection = { citations: Citation[]; index: number; answer: string; line?: string };

export function CitedText({ answer, citations, open }: {
  answer: string; citations: Citation[]; open: (index: number, line: string) => void;
}) {
  return <>{answer.split("\n").map((line,row)=><span key={row}>{row>0&&"\n"}{line.split(/(\[E[1-9]\d*\])/g).map((part,i)=>{
    const index = Number(part.slice(2,-1))-1;
    if (i%2===0 || !citations[index]) return part;
    return <button className={s.ref} key={i} onClick={()=>open(index,line)}
      aria-label={'Read source '+(index+1)} title={citations[index].doc_title}>{index+1}</button>;
  })}</span>)}</>;
}

function location(c:Citation){
  return c.section_path?.join(" / ") || 'Section #'+c.chunk_index;
}

export function Sources({ selection, onChange, close }: {
  selection: Selection; onChange: (selection: Selection)=>void; close: ()=>void;
}) {
  const { citations, index, answer }=selection;
  const c=citations[index];
  const url=c.source_url && /^https:\/\/(?:[a-z0-9-]+\.)*monash\.edu(?:\/|$)/i.test(c.source_url) ? c.source_url : null;
  const [error,setError]=useState(false);
  const [copied,setCopied]=useState(false);
  const panel=useRef<HTMLDialogElement>(null);
  const scroll=useRef<HTMLDivElement>(null);
  useEffect(()=>{
    const el=panel.current!;
    const media=window.matchMedia("(max-width: 1120px)");
    function display(){
      if (el.open) el.close();
      if (media.matches) el.showModal();
      else el.show();
    }
    display();
    media.addEventListener("change",display);
    return ()=>{media.removeEventListener("change",display); el.close()};
  },[]);
  useEffect(()=>{
    setError(false);setCopied(false);
    scroll.current?.scrollTo(0,0);
  },[c,selection.line]);
  useEffect(()=>{
    const escape=(e:KeyboardEvent)=>{if(e.key==="Escape")close()};
    document.addEventListener("keydown",escape);
    return ()=>document.removeEventListener("keydown",escape);
  },[close]);

  const title=c.doc_title||c.doc_id||"Policy source";
  const citedLine=selection.line??answer.split(/\n/).find(line=>line.includes('[E'+(index+1)+']'));
  const sentence=citedLine?.replace(/\s*\[E\d+\]/g,"").trim();
  const offset=sentence && sentence.length>=5 ? c.snippet?.indexOf(sentence) : -1;
  return <dialog className={s.reader} ref={panel} aria-label="Policy sources" onCancel={close}
    onClick={event=>{if(event.target===event.currentTarget)close()}}>
    <div className={s.readInner}>
      <header><Icon name="book"/> Policy sources <button aria-label="Close sources" onClick={close}><Icon name="close"/></button></header>
      <div className={s.readScroll} ref={scroll}>
        {citations.length>1 && <nav aria-label="Choose a source">{citations.map((entry,i)=>
          <button key={i} aria-pressed={index===i} onClick={()=>onChange({citations,answer,index:i})}>
            <b>{i+1}</b><span>{entry.doc_title||entry.doc_id}</span></button>)}</nav>}
        <div className={s.paper} aria-live="polite">
          <div className={s.eyebrow}>Source {index+1} of {citations.length}</div>
          <h2>{url?<a href={url} target="_blank" rel="noopener noreferrer">{title} <Icon name="external" size={16}/></a>:title}</h2>
          <div className={s.location}>{location(c)}</div>
          <h3>Original excerpt</h3>
          <blockquote>{offset>=0 && sentence ? <>{c.snippet.slice(0,offset)}<mark>{sentence}</mark>{c.snippet.slice(offset+sentence.length)}</> : c.snippet||"No excerpt returned."}</blockquote>
          {sentence && offset<0 && <><h3>In the answer</h3><p>{sentence}</p></>}
          <dl>{[["Department",departmentLabel(c.dept_id)],["Authority",c.authority],["Campus",c.campus_scope],["Reviewed",c.reviewed_at]].map(([k,v])=>v?<div key={k}><dt>{k}</dt><dd>{v}</dd></div>:null)}</dl>
          {!url&&<p className={s.subtle}>No public link was supplied for this excerpt.</p>}
          {c.snippet&&<button className={s.outline} onClick={async()=>{
            try{await navigator.clipboard.writeText([title,location(c),c.snippet,url].filter(Boolean).join("\n"));setCopied(true);setError(false)}
            catch{setError(true)}
          }}><Icon name={copied?"check":"copy"} size={16}/>{copied?"Copied":"Copy citation"}</button>}
          {error&&<p role="alert">Select the excerpt to copy it manually.</p>}
        </div>
      </div>
    </div>
  </dialog>
}
