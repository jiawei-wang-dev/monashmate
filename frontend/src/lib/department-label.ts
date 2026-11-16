const departments: Record<string, string> = {
  "academic-affairs": "Academic Affairs",
  "student-support": "Student Support",
  "student-finance": "Student Finance",
  "human-resources": "Human Resources",
  "graduate-research": "Graduate Research",
  "monash-abroad": "Monash Abroad",
  "campus-safety-and-accommodation": "Campus Safety and Accommodation",
  dept_jwc: "Academic Affairs",
  dept_xsc: "Student Affairs",
  dept_cwc: "Finance",
  dept_rsc: "Human Resources",
  dept_yjsy: "Graduate School",
  dept_zfxy: "Sino-French Institute",
  dept_hqaq: "Logistics & Security",
};

export function departmentLabel(id: string, name?: string, englishName?: string): string {
  if (englishName) return englishName;
  if (Object.hasOwn(departments, id)) return departments[id];
  if (name && !/\p{Script=Han}/u.test(name)) return name;
  return id || "Department";
}
