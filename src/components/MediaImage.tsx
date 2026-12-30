import { useState } from 'react';
import { Film } from 'lucide-react';

interface MediaImageProps {
  src?: string;
  alt: string;
  className?: string;
  fallbackLabel?: string;
}

export function MediaImage({ src, alt, className = '', fallbackLabel }: MediaImageProps) {
  const [failedSrc, setFailedSrc] = useState<string | null>(null);

  if (!src || failedSrc === src) {
    return (
      <div
        className={`flex flex-col items-center justify-center bg-gradient-to-br from-[#1A202C] via-[#131720] to-[#0B0D11] text-[#64748B] select-none ${className}`}
        role="img"
        aria-label={alt}
      >
        <Film className="w-5 h-5 mb-1.5 text-[#475569]" strokeWidth={1.6} />
        {fallbackLabel && (
          <span className="text-[11px] px-2 text-center truncate max-w-full text-[#64748B]">
            {fallbackLabel}
          </span>
        )}
      </div>
    );
  }

  return (
    <img
      src={src}
      alt={alt}
      referrerPolicy="no-referrer"
      onError={() => setFailedSrc(src)}
      className={className}
    />
  );
}
