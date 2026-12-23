import { useState } from "react";

import { useBrandValue } from "@/config/site";
import { Logo } from "@/components/icons";

type BrandLogoProps = {
  size?: number;
  className?: string;
  alt?: string;
};

export const BrandLogo = ({
  size = 24,
  className,
  alt = "",
}: BrandLogoProps) => {
  const logoUrl = useBrandValue("app_logo");
  const [failedUrl, setFailedUrl] = useState("");

  if (!logoUrl || logoUrl === failedUrl) {
    return <Logo className={className} size={size} />;
  }

  return (
    <img
      alt={alt}
      className={className}
      height={size}
      src={logoUrl}
      width={size}
      onError={() => setFailedUrl(logoUrl)}
    />
  );
};
