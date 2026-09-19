export default function LogoMark({ className = 'w-6 h-6' }: { className?: string }) {
  return (
    <svg viewBox="0 0 24 24" className={className} role="img" aria-label="VibesWAF">
      <g transform="translate(12 12) scale(0.82) translate(-12 -12)">
        <path
          d="M12 1.4 3.6 4.4v9.1c0 4.6 3.5 8.7 8.4 9.8 4.9-1.1 8.4-5.2 8.4-9.8V4.4L12 1.4Z"
          transform="translate(12 11.7) scale(1 0.768) translate(-12 -12)"
          fill="currentColor"
        />
        <text
          x="12"
          y="13.7"
          textAnchor="middle"
          fontSize="6"
          fontWeight="700"
          letterSpacing="-0.3"
          fill="var(--color-primary)"
        >
          VW
        </text>
      </g>
    </svg>
  )
}
