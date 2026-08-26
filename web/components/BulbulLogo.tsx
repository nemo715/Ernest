"use client";

// Red-whiskered bulbul mark based on the supplied reference photo:
// black swept crest, white throat and belly, brown wing, red cheek and vent,
// and a long dark tail perched over a flowering branch.
import { CSSProperties } from "react";

export function BulbulLogo({
  size = 28,
  style,
}: {
  size?: number;
  style?: CSSProperties;
}) {
  return (
    <svg
      width={size}
      height={size}
      viewBox="0 0 64 64"
      fill="none"
      aria-hidden
      style={style}
    >
      {/* flower cluster: stems and petals visibly grow from the branch */}
      <g fill="none" stroke="#68784f" strokeWidth="0.8" strokeLinecap="round">
        <path d="M50.9 41.1 C50.3 37.2 49.4 33.4 48.4 29.6" />
        <path d="M52.1 40.8 C53.1 36.6 54.6 32.4 56.7 28.8" />
        <path d="M53.1 40.3 C55.6 37.1 58.1 34.6 60 34.6" />
      </g>
      <g fill="#d93449" stroke="#a6283b" strokeWidth="0.55" strokeLinejoin="round">
        <path d="M49.1 38.2 C47.1 34.1 46.2 29.2 47.2 25 C49.6 29.1 50.5 34 50.1 38.6 Z" />
        <path d="M50.4 37.2 C50.5 31.8 52.1 26 54.7 22.6 C55.1 28.3 53.7 34.3 51.8 38.5 Z" fill="#ef4052" />
        <path d="M52.1 39.1 C54.3 33.8 57.9 29.5 60.8 27.8 C60 33.3 56.6 38.2 53.2 40.8 Z" />
        <path d="M50.8 40.3 C49.7 36.6 50.1 32.5 51.7 29.4 C52.5 34 52.2 37.5 51.8 40.7 Z" fill="#e64052" />
      </g>
      <g fill="#b38a68" stroke="#805c48" strokeWidth="0.45">
        <circle cx="49.9" cy="40.7" r="1.35" />
        <circle cx="52.1" cy="40.5" r="1.5" />
        <circle cx="54.1" cy="39.9" r="1.25" />
      </g>

      {/* tail — long, dark and slightly blue-grey like the reference bird */}
      <g className="bulbul-tail">
        <path
          fill="#2c3942"
          stroke="#172229"
          strokeWidth="0.75"
          d="M29.2 35.2
             C29.2 43.7 28.3 52.3 28.9 58.9
             C29.3 61.4 31.4 62.3 33 60.3
             C33.9 51.5 34.3 42.3 34 35.7
             Z"
        />
        <path
          fill="#58656e"
          stroke="#25323a"
          strokeWidth="0.7"
          d="M33.6 35.3
             C34.4 44.3 35.3 53.5 36.2 60
             C37.1 62.1 39.2 61.6 40 59.4
             C39.2 50.2 38.3 41.5 37 35.1
             Z"
        />
        <path
          fill="#e8edf0"
          d="M29 57.2 C30.3 58.2 31.5 60.7 32.9 60.1 C32.5 61.6 30.4 62 29.4 60.1 Z"
        />
        <path
          fill="#f4f6f5"
          d="M36.2 58.2 C37.2 59.5 38.7 61.2 39.7 59.3 C39.8 60.9 38 62 36.9 60.7 Z"
        />
      </g>

      {/* dark body and brown wing */}
      <path
        fill="#3d474a"
        stroke="#27343a"
        strokeWidth="0.55"
        d="M22.1 19.8
           C19.5 24.4 19.2 32.5 22 38.8
           C24.6 44.3 30.4 46.6 36.8 44.3
           C42.2 42.3 44 36.7 42.1 30
           C40.3 23.9 35.2 19.2 29.1 18.5
           C26.2 18.2 23.8 18.6 22.1 19.8 Z"
      />
      <path
        fill="#7b5244"
        stroke="#613e35"
        strokeWidth="0.65"
        d="M29.2 21.2
           C35.6 21.1 40.7 26.3 41.7 32.3
           C42.4 37.6 39.2 42.3 34.1 44
           C31 41.1 29.1 36.1 28.7 30.3
           C28.4 26.4 28.4 23.5 29.2 21.2 Z"
      />
      <path
        d="M31 23.2 C35.1 28.6 37.1 35.8 35.9 41.4 M33.7 22.6 C37.4 28.5 39 34.8 38 39.2"
        stroke="#a87563"
        strokeWidth="0.7"
        strokeLinecap="round"
        opacity="0.75"
      />

      {/* white throat and belly */}
      <path
        fill="#f4f7f5"
        d="M22.8 21.1
           C20.3 24.4 20.5 30.7 22.5 36.1
           C24.5 41.7 28.2 44.4 33.2 43
           C31 38.2 29.5 32.7 29.3 27.1
           C28.2 23.7 25.7 21.2 22.8 21.1 Z"
      />
      <path
        fill="#dfe7e7"
        d="M23.2 30.2 C24.4 35.9 27 41.2 31.4 43.1 C28.3 44 25.1 41.5 23.4 37.2 C22.1 34 21.9 31.8 23.2 30.2 Z"
        opacity="0.8"
      />

      {/* red undertail coverts */}
      <path
        fill="#dc3048"
        d="M29.6 37.2 C32 38.8 35.5 39 38.1 37.1 C38.6 40 37.5 42.6 35.2 43.6 C32.6 42.7 30.7 40.5 29.6 37.2 Z"
      />

      {/* black head and swept-back crest */}
      <path
        fill="#172128"
        d="M18.7 15.1
           C18.9 10.8 22.1 8.3 26.3 8.9
           C31.2 9.2 34 12.7 33.3 17.3
           C32.7 21.4 29.8 24.8 26.3 25.7
           C22.4 24.7 19.3 21.4 18.7 15.1 Z"
      />
      <path
        fill="#10191f"
        stroke="#0b1217"
        strokeWidth="0.6"
        strokeLinejoin="round"
        d="M19.5 14.3
           C20.2 10.7 22.4 8.1 25.3 6.8
           L26.7 3.5 L27.5 7.1
           L31.8 3.9 L30.7 7.7
           L36 5.8 L32.8 9.4
           L39.3 8.3 L34.2 12.5
           C29.4 15.1 24.2 15.4 19.5 14.3 Z"
      />

      {/* red cheek patch and white throat transition */}
      <path
        fill="#e52f46"
        d="M27.2 15.2 C30.6 14.7 33.5 16 34 18.5 C34.3 20.7 32.4 22.2 29.4 22.1 C28 21.1 27.3 18.7 27.2 15.2 Z"
      />
      <path
        fill="#f8faf8"
        d="M19.2 18.6 C18.8 22.1 20.3 26 23.4 28.7 C25.4 30.3 28.6 29.2 30.3 27 C27.7 24.1 26.5 21.1 26.2 18.4 C23.8 17.4 21.1 17.6 19.2 18.6 Z"
      />

      {/* beak, eye and red whisker */}
      {/* short, slim, slightly down-curved bulbul bill — not a long kingfisher bill */}
      <path
        fill="#17252d"
        d="M20.2 16.3
           C18.3 16 16.2 16.5 14.3 17.4
           C13.5 17.8 12.8 18.2 12.3 18.6
           C15.1 18.5 17.8 18 20.3 17.3
           C20.6 17 20.5 16.5 20.2 16.3 Z"
      />
      <path
        fill="#0e171d"
        d="M12.3 18.6 C14.8 19.1 17.3 18.8 19.7 17.7 C17.3 18.1 14.8 18.2 12.3 18.6 Z"
      />
      <circle cx="25.8" cy="15.8" r="1.45" fill="#060b0e" />
      <circle cx="26.25" cy="15.35" r="0.45" fill="#ffffff" />
      <path
        fill="#ef334b"
        d="M26.8 21 C25.7 22.4 25.7 24.1 26.8 25.1 C27.5 25.8 28.3 25.2 28.5 24.2 C27.6 23.8 27.6 22.5 28.5 21.5 C28.7 21.1 27.8 20.7 26.8 21 Z"
      />

      {/* branch crossing in front of the feet */}
      <path
        d="M5 47 C16 45.2 27 46.2 37 44.1 C46 42.2 53 38.8 59 35.3"
        stroke="#6f5043"
        strokeWidth="3.1"
        strokeLinecap="round"
        fill="none"
      />
      <path
        d="M6 46.2 C18 44.8 28 45.7 38 43.7 C47 41.8 53.5 38.5 58 35.8"
        stroke="#b18b72"
        strokeWidth="0.7"
        strokeLinecap="round"
        fill="none"
        opacity="0.8"
      />

      {/* feet gripping the branch */}
      <g stroke="#23323a" strokeWidth="1.25" strokeLinecap="round" fill="none">
        <path d="M28.2 41.2 L28.5 45.3 M26.1 46.2 C27.4 44.7 29.1 44.5 30.7 46.1" />
        <path d="M33.5 41.8 L33.8 44.7 M31.7 45.8 C33 44.4 34.8 44.3 36.1 45.4" />
      </g>
    </svg>
  );
}
