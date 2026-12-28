// The PD and UX hosts opt into this journey. Other reviews keep their own scope.
export const workbenchChecks = {
  entry: "首次加入后重开第二台电脑的原入口，不预填主机网址",
  history: "两端能找到同一会话和进度，一端处理审批后另一端不再允许重复决定，切回本机仍有原来的私有历史",
  primary: "从第二台电脑在同名项目中选主机，核对实际执行目录和回复。第二台刚唤醒、暂时不能接任务时，仍能选主机的可用项目，不要求重开小刺",
  secondary: "从主机在同名项目中选第二台电脑，核对实际执行目录和回复",
  android: "在 Android 接手同一会话，收到追问回复，电脑仍在原线程",
  ios: "在 iOS 接手同一会话，收到追问回复，电脑仍在原线程",
  recovery: "主工作台离线时保留草稿，重连后原处继续，不改派、不重发。审批回执丢失时只重读，迟到的旧列表不能恢复按钮",
  upgrade: "从旧版升级两台电脑，核对原配对、授权和会话恢复，完成下一步"
};
