import { useId, type ReactNode } from "react";

// Three different exposures from the same walk. The warm edit travels
// across the prints once. The resting drawing also works without motion.
export function HouseholdPrints({ file }: { file: boolean }) {
  const id = useId();
  const paint = (name: string) => 'url(#' + id + name + ')';
  function print(position: string, x: number, y: number, angle: number, scene: ReactNode) {
    return <g transform={`translate(${x} ${y}) rotate(${angle} 49 55)`}>
      <g className={"hh-print " + position}>
        <rect width="98" height="110" rx="6" fill="#fffaf2" />
        <g transform="translate(5 5)" clipPath={paint("printWindow")}>
          <rect width="88" height="96" fill={paint("sky")} />
          {scene}
        </g>
      </g>
    </g>;
  }
  return <svg aria-hidden="true" viewBox="0 0 340 140" className="hh-prints">
    <defs>
      <linearGradient id={id+"sky"} x1="0" x2="0" y1="0" y2="1">
        <stop stopColor="#ee8b72"/><stop offset=".56" stopColor="#ffd596"/><stop offset="1" stopColor="#ffeaca"/>
      </linearGradient>
      <linearGradient id={id+"sea"} x1="0" x2=".23" y1="0" y2="1">
        <stop stopColor="#feb778"/><stop offset=".45" stopColor="#bd7c79"/><stop offset="1" stopColor="#584d75"/>
      </linearGradient>
      <clipPath id={id+"printWindow"}><rect width="88" height="96" rx="2"/></clipPath>
      <path id={id+"birds"} d="M0 2 Q3 1 5 4 Q7 -1 11 0 M14 6 Q17 5 18 7 Q20 4 22 4" fill="none" stroke="#39364c" strokeLinecap="round"/>
      <path id={id+"pine"} d="M0 0 L-3 9 -1 8 -5 15 -2 14 -6 20 -1 19 -1 24 1 24 1 19 6 20 2 14 5 15 1 8 3 9Z"/>
    </defs>
    {print("hh-left",38,19,-10,<>
      <circle cx="33" cy="32" r="14" fill="#fff1be"/>
      <path d="M0 49 16 40 29 48 58 18 88 49V96H0Z" fill="#df775d"/>
      <path d="M29 48 58 18 52 34 49 33 42 44 41 38Z" fill="#fff5d9"/>
      <path d="M50 96 0 43V34L47 62 77 44 88 46V96Z" fill="#975067"/>
      <path d="M0 41 Q29 60 43 61 T88 51V96H0Z" fill="#584266"/>
      <path d="M25 62 Q56 63 60 70 Q62 74 52 75 T50 87 L39 95H2Q10 77 46 73T25 62Z" fill="#f5ae78"/>
      <g fill="#302d49">
        <path d="M0 66 22 75 38 96H0ZM39 96 70 77 88 71V96Z"/>
        <use href={"#"+id+"pine"} transform="translate(9 34) scale(1.9)"/>
        <use href={"#"+id+"pine"} transform="translate(20 53) scale(1.3)"/>
        <use href={"#"+id+"pine"} transform="translate(75 46) scale(1.6)"/>
      </g>
    </>)}
    {print("hh-right",204,19,10,<>
      <circle cx="57" cy="32" r="18" fill="#fff1be"/>
      <use href={"#"+id+"birds"} transform="translate(13 20) scale(.62)"/>
      <path d="M0 49 Q26 32 50 48 T88 44V96H0Z" fill="#db755a"/>
      <path d="M0 49 35 53 88 31V96H0Z" fill="#954865"/>
      <path d="M0 59 Q15 67 41 67 T88 51V96H0Z" fill="#503d60"/>
      <path d="M0 60 Q27 55 64 76 L88 81V96H0Z" fill="#2b2e49"/>
      <path d="M17 55 Q47 48 56 54 T38 61 T78 75 L48 76 Q-5 60 36 58 T17 55Z" fill="#ec9c76"/>
      <g fill="#302d49">
        <use href={"#"+id+"pine"} transform="translate(76 38) scale(2.25)"/>
        <use href={"#"+id+"pine"} transform="translate(65 57) scale(1.35)"/>
      </g>
    </>)}
    {print("hh-center",121,9,0,<>
      <circle cx="44" cy="43" r="23" fill="#fff3be"/>
      <path d="M0 47 18 44 26 48 37 49 44 53 68 42 88 36V64H0Z" fill="#d66957"/>
      <path d="M0 44 26 50 37 56H0ZM88 45 76 46 59 56H88Z" fill="#934765"/>
      <path d="M0 55H88V96H0Z" fill={paint("sea")}/>
      <path d="M26 55H62L50 58 59 59 33 60 50 62 38 65 47 66 42 70 44 82 40 71 33 68 37 64 26 62 36 58Z" fill="#ffe392"/>
      <use href={"#"+id+"birds"} transform="translate(50 19) rotate(-8)"/>
      <path d="M0 69 24 79 34 94 73 83 88 71V96H0Z" fill="#313049"/>
      <path d="M49 70 55 73 66 73 70 70Z" fill="#24233b"/>
      <path d="M58 48 58 68 48 68ZM60 51 69 68H60Z" fill="#fff4ce"/>
    </>)}
    {file && <g className="hh-file">
      <path d="M195 72H223L235 84V123H195Z" fill="var(--card)" stroke="var(--ink)" strokeLinejoin="round"/>
      <path d="M223 73V84H234M203 92H225M203 98H216" stroke="var(--ink)" fill="none" strokeLinecap="round"/>
      <circle cx="228" cy="115" r="13" fill="var(--ruby)"/>
      <path d="M228 108V120 M222 114 228 120 234 114" stroke="var(--card)" fill="none" strokeLinecap="round"/>
    </g>}
  </svg>;
}
