import * as React from "react";

import { IconSvgProps } from "@/types";

export const Logo: React.FC<IconSvgProps> = ({ size = 36, ...props }) => (
  <svg
    aria-hidden="true"
    height={size}
    viewBox="0 0 64 64"
    width={size}
    {...props}
  >
    <path
      className="fill-[#00877D] dark:fill-[#54D8C1]"
      d="M32.9 3.9c1.3-1.1 3-.1 2.7 1.6L29.1 36c-6.1-1.6-12.3-3.1-20.5-2 4.7-10.3 13.1-21.6 24.3-30.1Z"
    />
    <path
      className="fill-[#2CC1A5] dark:fill-[#B2F3DB]"
      d="M39.3 11.6c7.1 5.9 12.7 14.7 14.4 22.7-5.7 1.8-11.8 3-19.8 2.3l5.4-25Z"
    />
    <path
      className="fill-[#006D68] dark:fill-[#54D8C1]"
      d="M3.1 39.2C20 34.7 32.3 48.4 59.5 37c1.4-.6 2.5.7 1.6 2-5.4 8.3-12 12.6-22.1 12-10.1-.6-16.9-7.4-28.9-3.6l-7.4-6.1c-.9-.8-.7-1.8.4-2.1Z"
    />
    <path
      className="fill-[#19AE9C] dark:fill-[#26B8AA]"
      d="M7.1 55.1c15.1-12.4 29.5 6.9 48.3-2.7-15.8 17.7-30.8-1.8-47.6 4.5-1.4.5-1.9-.9-.7-1.8Z"
    />
  </svg>
);
