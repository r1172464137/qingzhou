import Network from "./network";

export interface Member {
  id: number;
  username: string;
  roleId: 0 | 2;
  enabled: boolean;
  subscriptionIds: number[];
}

export interface MemberList {
  items: Member[];
  selfId: number;
  adminPasswordDisabled: boolean;
}

interface MemberCreate {
  username: string;
  password: string;
  roleId: Member["roleId"];
  subscriptionIds: number[];
}

interface MemberUpdate {
  id: number;
  enabled: boolean;
  password?: string;
  subscriptionIds: number[];
  original: Pick<Member, "enabled" | "subscriptionIds">;
}

export const getMembers = () => Network.post<MemberList>("/member/list");
export const createMember = (data: MemberCreate) =>
  Network.post("/member/create", data);
export const updateMember = (data: MemberUpdate) =>
  Network.post("/member/update", data);
