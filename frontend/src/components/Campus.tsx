import type { SVGProps } from "react";

export function Mark(props: SVGProps<SVGSVGElement>) {
  return <svg viewBox="0 0 40 40" width="34" height="34" aria-hidden="true" {...props}>
    <path fill="#1959dc" d="M2 8q0-4 4-2l13 7v23L5 29q-3-1-3-5Z"/>
    <path fill="#387dff" d="M38 8q0-4-4-2l-13 7v23l14-7q3-1 3-5Z"/>
    <path fill="#98c2ff" d="m10 5 10-5 10 5-10 5z"/>
    <path d="m7 25 1-11 6 10 1-5m18 6-1-11-6 10-1-5" fill="none" stroke="white" strokeWidth="2.4" strokeLinecap="round" strokeLinejoin="round"/>
  </svg>
}

// Original elevation study of the Learning and Teaching Building at Clayton.
// Keep the glazing, shading blades and stepped roofs distinct at phone scale.
export function Campus() {
  return <svg viewBox="0 0 670 202" width="100%" role="img" aria-label="Learning and Teaching Building, Monash University Clayton" focusable="false">
    <defs>
      <linearGradient id="sky" x2="0" y2="1">
        <stop stopColor="#fff"/><stop offset=".6" stopColor="#e6f2ff"/><stop offset="1" stopColor="#fff"/>
      </linearGradient>
      <linearGradient id="edge">
        <stop stopColor="white" stopOpacity="0"/><stop offset=".16" stopColor="white"/>
        <stop offset=".84" stopColor="white"/><stop offset="1" stopColor="white" stopOpacity="0"/>
      </linearGradient>
      <mask id="crop"><path d="M0 0h670v202H0z" fill="url(#edge)"/></mask>
      <linearGradient id="atrium" x2=".2" y2="1">
        <stop stopColor="#edfaff"/><stop offset=".48" stopColor="#89c0ff"/><stop offset="1" stopColor="#3673dd"/>
      </linearGradient>
      <linearGradient id="clerestory" x2="0" y2="1">
        <stop stopColor="#82affb"/><stop offset=".72" stopColor="#ebfaff"/><stop offset="1" stopColor="#84b8fa"/>
      </linearGradient>
      <linearGradient id="finsBase" x2="0" y2="1">
        <stop stopColor="#75a7fb"/><stop offset="1" stopColor="#275dc5"/>
      </linearGradient>
      <pattern id="store" width="14" height="29" patternUnits="userSpaceOnUse">
        <path fill="#4278ce" d="M0 0h14v29H0z"/>
        <path fill="#89b6fa" d="M0 9h12v20H0z"/>
        <path fill="#1b4d9e" d="M0 0h2v29H0zm0 8h14v2H0z"/>
        <path fill="white" d="M12 0h1v29h-1z"/>
      </pattern>
      <pattern id="mullion" width="11" height="17" patternUnits="userSpaceOnUse">
        <path d="M.6 17V.6H11" fill="none" stroke="#1e4fac" strokeWidth="1.15"/>
      </pattern>
      <pattern id="ribbon" width="19" height="27" y="10" patternUnits="userSpaceOnUse">
        <path d="M0 0h19v27H0z" fill="#cee6ff"/>
        <path d="M1 0h2v27H1z" fill="#4b86d9"/>
        <path d="m5 14 9-9" stroke="white" strokeWidth="2"/>
      </pattern>
      <pattern id="fins" width="4.7" height="13" patternUnits="userSpaceOnUse">
        <path d="M0 0h1.5v13H0z" fill="#174eba"/>
        <path d="M1.5 0h1v13h-1z" fill="#fff"/>
      </pattern>
      <pattern id="returns" width="3.6" height="13" patternUnits="userSpaceOnUse">
        <path d="M0 0h1.4v13H0z" fill="#123581"/>
        <path d="M1.4 0h.7v13h-.7z" fill="#82b4ff"/>
      </pattern>
      <pattern id="glass" width="12" height="28" patternUnits="userSpaceOnUse">
        <rect width="12" height="28" fill="#326be3"/>
        <path d="M1 0h8v27H1Z" fill="#aecfff"/><path d="M0 2h10L0 15" fill="#749ff8"/>
        <path d="M0 0v28m0-21h12" stroke="#fff" strokeWidth="1.2"/>
      </pattern>
      <g id="leaf">
        {Array.from({length:45},(_,i)=><ellipse key={i} cx={i*17%33-16} cy={(i*i*7+i*13)%25-12} rx={i%3+1.8} ry={i%4+1} transform={'rotate('+(i*47%170)+')'} fill="currentColor"/>)}
      </g>
      <g id="tree">
        <g color="#a9ccff">
          <use href="#leaf" x="-12" y="-51"/><use href="#leaf" x="8" y="-66"/><use href="#leaf" x="18" y="-46"/>
        </g>
        <g color="#6ea2fb"><use href="#leaf" x="-3" y="-53"/><use href="#leaf" x="13" y="-40"/></g>
        <g color="#2965d6"><use href="#leaf" transform="translate(-10 -42) scale(.7)"/><use href="#leaf" transform="translate(17 -35) scale(.65)"/></g>
        <path d="M-2 0q6-30-14-50Q0-36 0-29l6-36-3 35 18-15Q0-28 2 0Z" fill="#164cad"/>
      </g>
      <g id="person" fill="#1546aa"><circle cy="-15" r="2"/><path d="M-2-12h4l2 7H2l2 5H2L0-5l-2 5h-2l2-7z"/></g>
    </defs>
    <g mask="url(#crop)">
      <path fill="url(#sky)" d="M0 7h670v179H0z"/>
      <circle cx="348" cy="65" r="53" fill="#bfdcff"/>
      <path fill="white" d="M56 95q7-15 29-12 23-31 56-16 27-33 63 7 22-5 44 10l40 9ZM424 74q21-12 37-8 21-39 55-18 13-6 25 8 27-7 45 17Z"/>
      <g stroke="#a4c7fb" fill="none" strokeLinecap="round">
        <path d="M89 83q22-28 52-16 27-33 63 7 22-5 44 10m-107-9h91M424 74q21-12 37-8 21-39 55-18 13-6 25 8m-64 19h79M176 44h68m-47-5h19m200 47h64"/>
      </g>
      <path d="M223 55q7-1 11 4 2-6 9-8m-37-15q4 0 7 3 2-5 7-5m245-16q4 0 7 4 1-5 8-7m-4 20q6-1 9 4 4-6 10-7" fill="none" stroke="#457be2" strokeWidth="1.6"/>
      <g opacity=".42"><use href="#tree" transform="translate(98 178) scale(1.12)"/><use href="#tree" transform="translate(189 178) scale(1.15)"/><use href="#tree" transform="translate(549 174) scale(1.1)"/></g>
      <path fill="#bed9ff" d="M0 178v-46h65v-20h60v13h120v55h105v-69h106V96h87v23h94v59Z"/>
      <path fill="url(#glass)" opacity=".55" d="M22 139h156v36H22zm430-33h92v40h-92z"/>
      {/* The north-light roof steps up above the two glazed teaching wings. */}
      <path fill="#d9eaff" stroke="#527fcd" d="M117 74h425v65H117z"/>
      <path fill="#174ea9" d="M138 133h385v45H138z"/>
      <path fill="url(#store)" d="M140 151h373v27H140z"/>
      <path fill="#0d3898" d="M104 147h143l23 7h-99zm258 5 29-13h171l-51 15z"/>
      <path fill="#2c62bc" d="M131 148h3v31h-3zm105 0h3v31h-3zm145 0h3v31h-3zm98 0h3v31h-3zm52 0h3v31h-3z"/>
      <path fill="#a3caff" d="M260 92h108v86H260z"/>
      <path fill="url(#atrium)" d="M260 92h108v86H260z"/>
      <path fill="white" opacity=".6" d="m262 97 65 69h-22l-45-44zm45-3 55 59-9 1-54-60z"/>
      <path fill="#346ad3" d="M260 109h108v4H260zm0 39h110v4H260z"/>
      <path d="M263 128h32v16h17v-5h15v-6h15v-6h23v-4h-21v-4h-9v-5h-21v5h-9v5h-42Z" fill="#2462ce" opacity=".45"/>
      <path d="m276 155 94-28v-8l-96 29Z" fill="#6096ed" stroke="#1c4cae"/>
      <path d="m276 154 92-28" stroke="#0c3c9c" strokeWidth="3.5"/>
      <path d="m276 157 92-28" stroke="white" strokeWidth="1.8"/>
      <path d="M264 96h103v82H264z" fill="url(#mullion)"/>
      <path d="M262 153h104v6H262Z" fill="#2764c5"/>
      <path stroke="#164398" fill="url(#store)" d="M287 178v-17h61v17z"/>
      <path fill="#3972c8" stroke="white" strokeWidth="1.4" d="M291 178v-15h19v15m-10-15v15m24 0v-15h19v15m-10-15v15"/>
      <path fill="white" d="M256 157h113v2H256z"/>
      {[155,223,291,391,469].map((x,i)=><g key={x} transform={'translate('+x+' '+(i<3?61:34)+')'}>
        <path d="M0 36V0h19l42 22h15v14z" fill="url(#clerestory)"/>
        <path d="M0 35V0h13L1 6v29Zm15-33 39 23h20v-4L25 1Z" fill="#1746a7"/>
        <path d="M0 0h24l40 20h12v3H59L18 2H0z" fill="#5689ed" stroke="#1449a6" strokeWidth="1"/>
        <path d="M4 3h13l38 21" fill="none" stroke="white" strokeWidth="1.5"/>
        <path d="M9 5v30m10-30v30m10-25v25m10-19v19m10-14v14m10-10v10M0 29h73" stroke="#3364ba" strokeWidth=".95"/>
      </g>)}
      <path fill="#2858b4" d="M548 71V34h10v39z"/>
      <path fill="url(#clerestory)" stroke="#1f56b7" d="M386 57h52v87h-52z"/>
      <path d="M387 57h53v5h-53zm0 34h53v5h-53zm0 40h53v11h-53z" fill="#123f99"/>
      <path d="m388 90 38-29m-36 15 23-17m-14 48 39 27m-49-32 43 29" stroke="#397adc" strokeWidth="3"/>
      <path d="M390 63h42v75h-42z" fill="url(#mullion)"/>
      <path d="M391 60h43m-42 16h42m-42 20h42m-42 37h42" stroke="#2157b3" strokeWidth="2"/>
      <path d="M391 60v80m40-80v80" stroke="white" strokeWidth="2.3"/>
      {/* Fixed fins overlap the strips of glazing and project around the atrium. */}
      <path d="M105 75h140v73H105zM435 69h127v76H435z" fill="url(#finsBase)"/>
      {[0,1].map(i=><g key={i} transform={i?'translate(338 -3)':'translate(0 0)'}>
        <path d="M111 91h131v17H111zm0 27h131v17H111z" fill="url(#ribbon)" transform={i?'translate(-2.6 0) scale(.933 1)':undefined}/>
        <path d={i?'M101 89h119m-119 28h119':'M109 89h135m-135 28h135'} stroke="#0e3e9f" strokeWidth="3"/>
        <path d={i?'M101 91h119m-119 28h119':'M109 91h135m-135 28h135'} stroke="white" strokeWidth="1.5"/>
      </g>)}
      <path d="M105 75h140v73H105zM435 69h127v76H435z" fill="url(#fins)"/>
      <path d="M245 74l19 19v61l-19-6zm119 17 24-42v92l-24 12zm59-13 13-23v90l-13-4Z" fill="#1851b8"/>
      <path d="M245 74l19 19v61l-19-6zm119 17 24-42v92l-24 12zm59-13 13-23v90l-13-4Z" fill="url(#returns)"/>
      <path d="M105 75h140v73H105zm330-6h127v76H435zM264 94h100v59" fill="none" stroke="#194ca2" strokeWidth="1.5"/>
      <path d="M105 73h139m193-6h126M264 92h99m2-1 24-42v91" fill="none" stroke="white" strokeWidth="1.7"/>
      <path d="M105 148h140l19 6h18m82-1 24-12h36l11 4h127" stroke="#14387f" strokeWidth="3" fill="none"/>
      <path fill="#78abf8" d="M80 178h504l-51 7-196-5-158 7z"/>
      <path d="M188 189q61-12 136-10 60 1 154 9m-284 4q58-9 127-10" fill="none" stroke="#5386dd" strokeWidth="1.2"/>
      <path d="M208 167h31v6h-31zm238 1h24v5h-24z" fill="#3162bf" stroke="white"/>
      <use href="#tree" transform="translate(104 183) scale(1.66)"/>
      <use href="#tree" transform="translate(169 179) scale(-.82 .82)"/>
      <use href="#tree" transform="translate(546 184) scale(-1.76 1.76)"/>
      <use href="#tree" transform="translate(594 182) scale(1.01)"/>
      <path fill="#82aff5" d="M8 187q30-28 79-19 37-16 69 9 40-15 67 5l-71 6Zm469-3q18-23 43-12 30-17 59-1 31-12 71 13Z"/>
      <path fill="#417dde" d="M38 186q44-22 96-4l58 4Zm478 0q16-7 36-5 30-15 78 4Z"/>
      <path stroke="#487eda" strokeWidth="1.5" d="M30 187h185m270 0h158m-469 6h77m129 0h94m-183 4h76"/>
      <use href="#person" x="256" y="185"/><use href="#person" x="266" y="185"/>
      <use href="#person" transform="translate(315 179) scale(.76)"/>
      <use href="#person" transform="translate(407 186) scale(1.08)"/>
    </g>
  </svg>
}
