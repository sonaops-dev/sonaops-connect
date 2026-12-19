<template>
  <svg
    viewBox="0 0 156 88"
    aria-hidden="true"
    fill="none"
  >
    <defs>
      <linearGradient
        id="gateway-top"
        x1="0"
        y1="0"
        x2="1"
        y2="1"
      >
        <stop stop-color="#94DFFF" />
        <stop
          offset="1"
          stop-color="#3373FF"
        />
      </linearGradient>
      <linearGradient id="gateway-side">
        <stop stop-color="#408CFF" />
        <stop
          offset="0.5"
          stop-color="#2465F6"
        />
        <stop
          offset="0.5"
          stop-color="#114DC9"
        />
        <stop
          offset="1"
          stop-color="#338AFF"
        />
      </linearGradient>
    </defs>
    <g
      stroke="currentColor"
      stroke-linejoin="round"
    >
      <path d="M1 44h19l24 12m68-10 17-9h26M16 76l32-16m62 0 32 16M28 18l23 12m64-3 18-9" />
      <path
        d="m34 61 44-22 44 22-44 22z"
        fill="currentColor"
        fill-opacity=".2"
      />
      <circle
        v-for="[x, y] in [
          [28, 18],
          [133, 18],
          [16, 76],
          [142, 76],
        ]"
        :key="x"
        :cx="x"
        :cy="y"
        r="3"
        fill="var(--color-bg-2)"
        stroke-width="2"
      />
    </g>
    <g
      v-for="y in [36, 20, 4]"
      :key="y"
      :transform="'translate(78 ' + y + ')'"
    >
      <path
        d="M-34 17v10q0 2 2 3L-3 44q3 1.5 6 0l29-14q2-1 2-3V17"
        fill="url(#gateway-side)"
      />
      <path
        d="M-32 14L-3 0q3-1.5 6 0l29 14q4 2 0 4L3 32q-3 1.5-6 0l-29-14q-4-2 0-4Z"
        stroke="#BDE5FF"
        fill="url(#gateway-top)"
      />
      <path
        d="M-28 26l10 5m25 5 2-1m3-1.5 2-1"
        stroke="white"
        stroke-width="2"
        stroke-linecap="round"
      />
    </g>
    <path
      d="m65 20 13-6 13 6-13 6z"
      stroke="white"
      stroke-width="2"
      stroke-linejoin="round"
    />
  </svg>
</template>
