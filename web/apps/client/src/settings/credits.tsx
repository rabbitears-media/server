// Settings' Credits: the services the server uses and the open-source packages this client bundles.
import { useQuery } from "@tanstack/react-query";
import { ok } from "@rabbit-ears/core";
import { Credits, ErrorLine, loadOpenSource, messageOf } from "@rabbit-ears/web-ui";
import { useSession } from "../session";
import { Heading } from "./ui";

export default function CreditsPane() {
  const { api } = useSession();
  const sources = useQuery({ queryKey: ["credits"], queryFn: () => ok(api.GET("/credits")) });
  const packages = useQuery({ queryKey: ["open-source"], queryFn: loadOpenSource });
  const error = sources.error ?? packages.error;
  return (
    <>
      <Credits
        heading={Heading}
        sources={sources.data?.sources ?? []}
        packages={packages.data ?? []}
      />
      <ErrorLine message={error ? messageOf(error) : undefined} />
    </>
  );
}
