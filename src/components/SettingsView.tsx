import React, { useEffect, useState } from 'react';
import {
  AlertCircle,
  Bell,
  CheckCircle2,
  Copy,
  Loader2,
  Minus,
  Plug,
  Plus,
  RefreshCw,
  Trash2,
  X,
} from 'lucide-react';
import type {
  MCPStatus,
  SaveSettingsInput,
  SettingsView as SettingsData,
  TestConnectionResult,
} from '../shared/types';
import { pad2 } from '../shared/dateUtils';

interface SettingsViewProps {
  settings: SettingsData;
  mcpStatus: MCPStatus | null;
  onSave: (input: SaveSettingsInput) => Promise<SettingsData>;
  onTestConnection: (input?: {
    jiraUrl?: string;
    jiraEmail?: string;
    jiraToken?: string;
    tempoToken?: string;
  }) => Promise<TestConnectionResult>;
  onSendTestReminder: () => Promise<void>;
  onToggleMCP: (enabled: boolean) => Promise<MCPStatus>;
  onSyncMCP: () => Promise<MCPStatus>;
}

const ToggleSwitch: React.FC<{
  checked: boolean;
  onChange: (next: boolean) => void;
  ariaLabel: string;
}> = ({ checked, onChange, ariaLabel }) => (
  <button
    type="button"
    role="switch"
    aria-checked={checked}
    aria-label={ariaLabel}
    onClick={() => onChange(!checked)}
    className={`relative inline-flex h-[20px] w-[36px] shrink-0 rounded-full transition-colors duration-150 ${
      checked ? 'bg-[#18181B]' : 'bg-[#D4D4CE]'
    }`}
  >
    <span
      className={`inline-block h-[16px] w-[16px] rounded-full bg-white shadow-[0_1px_2px_rgba(0,0,0,0.12)] transform transition-transform duration-150 mt-[2px] ${
        checked ? 'translate-x-[18px]' : 'translate-x-[2px]'
      }`}
    />
  </button>
);

function normalizeTime24(raw: string): string | null {
  const trimmed = raw.trim().replace(/[：.]/g, ':');
  if (!trimmed) return null;
  let hh: number;
  let mm: number;
  if (/^\d{1,2}:\d{1,2}$/.test(trimmed)) {
    const [h, m] = trimmed.split(':');
    hh = Number(h);
    mm = Number(m);
  } else if (/^\d{3,4}$/.test(trimmed)) {
    const padded = trimmed.padStart(4, '0');
    hh = Number(padded.slice(0, 2));
    mm = Number(padded.slice(2, 4));
  } else {
    return null;
  }
  if (!Number.isInteger(hh) || !Number.isInteger(mm) || hh < 0 || hh > 23 || mm < 0 || mm > 59) {
    return null;
  }
  return `${pad2(hh)}:${pad2(mm)}`;
}

export const SettingsView: React.FC<SettingsViewProps> = ({
  settings,
  mcpStatus,
  onSave,
  onTestConnection,
  onSendTestReminder,
  onToggleMCP,
  onSyncMCP,
}) => {
  const [jiraUrl, setJiraUrl] = useState(settings.jiraUrl);
  const [jiraEmail, setJiraEmail] = useState(settings.jiraEmail);
  const [jiraToken, setJiraToken] = useState('');
  const [tempoToken, setTempoToken] = useState('');

  const [confirmClearTokens, setConfirmClearTokens] = useState(false);
  const [clearingTokens, setClearingTokens] = useState(false);

  const [dailyTargetHours, setDailyTargetHours] = useState<number>(settings.dailyTargetHours);
  const [overtimeTargetHours, setOvertimeTargetHours] = useState<number>(
    settings.overtimeTargetHours || 8.5,
  );
  const [reminderEnabled, setReminderEnabled] = useState(settings.reminderEnabled);
  const [reminderTimes, setReminderTimes] = useState<string[]>(settings.reminderTimes);
  const [newTime, setNewTime] = useState('18:00');
  const [timeInputError, setTimeInputError] = useState<string | null>(null);
  const [workdaysOnly, setWorkdaysOnly] = useState(settings.workdaysOnly);
  const [autoLaunch, setAutoLaunch] = useState(settings.autoLaunch);

  const [saving, setSaving] = useState(false);
  const [saveMessage, setSaveMessage] = useState<string | null>(null);
  const [saveError, setSaveError] = useState<string | null>(null);

  const [testing, setTesting] = useState(false);
  const [testResult, setTestResult] = useState<TestConnectionResult | null>(null);

  const [reminderSent, setReminderSent] = useState(false);
  const [mcpBusy, setMcpBusy] = useState(false);
  const [mcpCopied, setMcpCopied] = useState(false);
  const [mcpSyncNote, setMcpSyncNote] = useState<string | null>(null);

  const handleToggleMCP = async (next: boolean) => {
    setMcpBusy(true);
    setMcpSyncNote(null);
    try {
      await onToggleMCP(next);
    } finally {
      setMcpBusy(false);
    }
  };

  const handleSyncMCP = async () => {
    setMcpBusy(true);
    setMcpSyncNote(null);
    try {
      const status = await onSyncMCP();
      const clients = status.syncedClients ?? [];
      const syncedCount = clients.filter((c) => c.status === 'synced').length;
      if (syncedCount > 0) {
        setMcpSyncNote(`已同步 ${syncedCount} 个客户端配置`);
      } else if (clients.some((c) => c.status === 'error')) {
        setMcpSyncNote(null);
      } else {
        setMcpSyncNote('未检测到可同步的客户端');
      }
      window.setTimeout(() => setMcpSyncNote(null), 3000);
    } finally {
      setMcpBusy(false);
    }
  };

  const handleCopyMCPConfig = async () => {
    const endpoint = mcpStatus?.endpoint || 'http://127.0.0.1:28491/mcp';
    const json = JSON.stringify({ mcpServers: { workdeck: { url: endpoint } } }, null, 2);
    try {
      await navigator.clipboard.writeText(json);
      setMcpCopied(true);
      window.setTimeout(() => setMcpCopied(false), 2000);
    } catch {
      // ignore clipboard errors
    }
  };

  useEffect(() => {
    setJiraUrl(settings.jiraUrl);
    setJiraEmail(settings.jiraEmail);
    setDailyTargetHours(settings.dailyTargetHours);
    setOvertimeTargetHours(settings.overtimeTargetHours || 8.5);
    setReminderEnabled(settings.reminderEnabled);
    setReminderTimes(settings.reminderTimes);
    setWorkdaysOnly(settings.workdaysOnly);
    setAutoLaunch(settings.autoLaunch);
  }, [settings]);

  const isDirty =
    jiraUrl.trim() !== settings.jiraUrl ||
    jiraEmail.trim() !== settings.jiraEmail ||
    jiraToken.trim().length > 0 ||
    tempoToken.trim().length > 0 ||
    dailyTargetHours !== settings.dailyTargetHours ||
    overtimeTargetHours !== (settings.overtimeTargetHours || 8.5) ||
    reminderEnabled !== settings.reminderEnabled ||
    workdaysOnly !== settings.workdaysOnly ||
    autoLaunch !== settings.autoLaunch ||
    reminderTimes.join(',') !== settings.reminderTimes.join(',');

  const handleReset = () => {
    setJiraUrl(settings.jiraUrl);
    setJiraEmail(settings.jiraEmail);
    setJiraToken('');
    setTempoToken('');
    setDailyTargetHours(settings.dailyTargetHours);
    setOvertimeTargetHours(settings.overtimeTargetHours || 8.5);
    setReminderEnabled(settings.reminderEnabled);
    setReminderTimes(settings.reminderTimes);
    setWorkdaysOnly(settings.workdaysOnly);
    setAutoLaunch(settings.autoLaunch);
    setTimeInputError(null);
    setSaveError(null);
    setSaveMessage(null);
  };

  const handleAddTime = () => {
    setTimeInputError(null);
    const normalized = normalizeTime24(newTime);
    if (!normalized) {
      setTimeInputError('请输入 24h 格式（如 18:00）');
      return;
    }
    if (reminderTimes.includes(normalized)) {
      setNewTime(normalized);
      return;
    }
    setReminderTimes([...reminderTimes, normalized].sort());
    setNewTime(normalized);
  };

  const handleRemoveTime = (time: string) => {
    setReminderTimes(reminderTimes.filter((t) => t !== time));
  };

  const handleSave = async () => {
    setSaveError(null);
    setSaveMessage(null);

    const targetNum = dailyTargetHours;
    if (!Number.isFinite(targetNum) || targetNum < 1 || targetNum > 16) {
      setSaveError('每日工时目标需在 1 到 16 小时之间');
      return;
    }

    setSaving(true);
    try {
      const payload: SaveSettingsInput = {
        jiraUrl: jiraUrl.trim(),
        jiraEmail: jiraEmail.trim(),
        dailyTargetHours: Math.round(targetNum * 100) / 100,
        overtimeTargetHours: Math.round(overtimeTargetHours * 100) / 100,
        reminderEnabled,
        reminderTimes,
        workdaysOnly,
        autoLaunch,
      };
      if (jiraToken.trim()) payload.jiraToken = jiraToken.trim();
      if (tempoToken.trim()) payload.tempoToken = tempoToken.trim();
      await onSave(payload);
      setJiraToken('');
      setTempoToken('');
      setSaveMessage('设置已保存');
      window.setTimeout(() => setSaveMessage(null), 2600);
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : '保存设置失败');
    } finally {
      setSaving(false);
    }
  };

  const handleConfirmClearTokens = async () => {
    setClearingTokens(true);
    setSaveError(null);
    setSaveMessage(null);
    try {
      await onSave({ clearTokens: true });
      setJiraToken('');
      setTempoToken('');
      setConfirmClearTokens(false);
      setTestResult(null);
      setSaveMessage('已清除 Token');
      window.setTimeout(() => setSaveMessage(null), 2600);
    } catch (err) {
      setSaveError(err instanceof Error ? err.message : '清除 Token 失败');
    } finally {
      setClearingTokens(false);
    }
  };

  const handleTestConnection = async () => {
    setTesting(true);
    setTestResult(null);
    try {
      const res = await onTestConnection({
        jiraUrl: jiraUrl.trim() || undefined,
        jiraEmail: jiraEmail.trim() || undefined,
        jiraToken: jiraToken.trim() || undefined,
        tempoToken: tempoToken.trim() || undefined,
      });
      setTestResult(res);
    } catch (err) {
      setTestResult({
        ok: false,
        jiraOk: false,
        tempoOk: false,
        message: err instanceof Error ? err.message : '连接测试失败',
      });
    } finally {
      setTesting(false);
    }
  };

  const handleTestReminder = async () => {
    await onSendTestReminder();
    setReminderSent(true);
    window.setTimeout(() => setReminderSent(false), 2600);
  };

  return (
    <div className="h-full flex flex-col">
      <div className="flex-1 desktop-scroll">
        <div className="mx-auto w-full max-w-[660px] px-6 pt-3 pb-2.5 flex flex-col gap-2.5">
          <header className="h-[26px] flex items-center">
            <h1 className="text-[17px] font-semibold tracking-[-0.02em] text-[#18181B]">
              设置
            </h1>
          </header>

          {/* Section 1: Jira & Tempo 连接 */}
          <section className="flex flex-col gap-1">
            <h2 className="text-[11.5px] font-medium text-[#71717A] px-1">Jira 与 Tempo 连接</h2>
            <div className="surface-card rounded-[12px] divide-y divide-[rgba(24,24,27,0.06)]">
              <div className="px-4 py-[6px] grid grid-cols-[126px_1fr] items-center gap-3">
                <label htmlFor="s-jira-url" className="text-[12.5px] font-medium text-[#52525B]">
                  Jira 站点地址
                </label>
                <input
                  id="s-jira-url"
                  type="url"
                  value={jiraUrl}
                  onChange={(e) => setJiraUrl(e.target.value)}
                  placeholder="https://your-team.atlassian.net"
                  className="surface-control h-[31px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                />
              </div>

              <div className="px-4 py-[6px] grid grid-cols-[126px_1fr] items-center gap-3">
                <label htmlFor="s-jira-email" className="text-[12.5px] font-medium text-[#52525B]">
                  Jira 邮箱
                </label>
                <input
                  id="s-jira-email"
                  type="email"
                  value={jiraEmail}
                  onChange={(e) => setJiraEmail(e.target.value)}
                  placeholder="name@company.com"
                  className="surface-control h-[31px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                />
              </div>

              <div className="px-4 py-[6px] grid grid-cols-[126px_1fr] items-center gap-3">
                <label htmlFor="s-jira-token" className="text-[12.5px] font-medium text-[#52525B]">
                  Jira API Token
                </label>
                <input
                  id="s-jira-token"
                  type="password"
                  value={jiraToken}
                  onChange={(e) => setJiraToken(e.target.value)}
                  placeholder={
                    settings.hasJiraToken ? '已保存（留空不变）' : '粘贴 Atlassian API Token'
                  }
                  className="surface-control h-[31px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                />
              </div>

              <div className="px-4 py-[6px] grid grid-cols-[126px_1fr] items-center gap-3">
                <label htmlFor="s-tempo-token" className="text-[12.5px] font-medium text-[#52525B]">
                  Tempo API Token
                </label>
                <input
                  id="s-tempo-token"
                  type="password"
                  value={tempoToken}
                  onChange={(e) => setTempoToken(e.target.value)}
                  placeholder={
                    settings.hasTempoToken ? '已保存（留空不变）' : '粘贴 Tempo API Token'
                  }
                  className="surface-control h-[31px] px-2.5 rounded-[7px] text-[12.5px] text-[#18181B] placeholder:text-[#A1A1AA] focus:border-[rgba(24,24,27,0.34)] focus:outline-none"
                />
              </div>

              {/* Connection Action Row */}
              <div className="px-4 py-[7px] flex items-center justify-between gap-3 flex-wrap">
                <div className="flex items-center gap-2 min-w-0">
                  <button
                    type="button"
                    data-testid="test-connection"
                    disabled={testing}
                    onClick={handleTestConnection}
                    className="surface-control h-[28px] px-2.5 rounded-[7px] hover:bg-[#F4F4F1] text-[#18181B] text-[12px] font-medium inline-flex items-center gap-1.5 disabled:opacity-55 transition-colors duration-120 shrink-0"
                  >
                    {testing ? (
                      <Loader2 className="w-[12.5px] h-[12.5px] animate-spin" />
                    ) : (
                      <Plug className="w-[12.5px] h-[12.5px] text-[#71717A]" strokeWidth={1.75} />
                    )}
                    <span>测试连接</span>
                  </button>

                  {testResult && (
                    <span
                      className={`inline-flex items-center gap-1 px-2 h-[24px] rounded-full border text-[11.5px] max-w-[260px] ${
                        testResult.ok
                          ? 'bg-[#F0FAF5] border-[#CBEAD9] text-[#176B46]'
                          : 'bg-[#FEF2F2] border-[#FECACA] text-[#DC2626]'
                      }`}
                    >
                      {testResult.ok ? (
                        <CheckCircle2 className="w-[12.5px] h-[12.5px] shrink-0" strokeWidth={1.75} />
                      ) : (
                        <AlertCircle className="w-[12.5px] h-[12.5px] shrink-0" strokeWidth={1.75} />
                      )}
                      <span className="truncate">{testResult.message}</span>
                    </span>
                  )}
                </div>

                {(settings.hasJiraToken || settings.hasTempoToken) && (
                  <div className="flex items-center gap-1.5 shrink-0">
                    {confirmClearTokens ? (
                      <>
                        <button
                          type="button"
                          data-testid="clear-tokens-confirm"
                          disabled={clearingTokens}
                          onClick={() => void handleConfirmClearTokens()}
                          className="h-[28px] px-2.5 rounded-[6px] bg-[#DC2626] hover:bg-[#B91C1C] text-white text-[12px] font-medium inline-flex items-center gap-1.5 disabled:opacity-60 transition-colors duration-120"
                        >
                          {clearingTokens && (
                            <Loader2 className="w-[12px] h-[12px] animate-spin" />
                          )}
                          <span>确认清除</span>
                        </button>
                        <button
                          type="button"
                          disabled={clearingTokens}
                          onClick={() => setConfirmClearTokens(false)}
                          className="h-[28px] px-2.5 rounded-[6px] border border-[#E6E5E0] bg-white hover:bg-[#F4F4F1] text-[#52525B] text-[12px] font-medium transition-colors duration-120"
                        >
                          取消
                        </button>
                      </>
                    ) : (
                      <button
                        type="button"
                        data-testid="clear-tokens-btn"
                        onClick={() => setConfirmClearTokens(true)}
                        className="h-[28px] px-2.5 rounded-[6px] border border-[#FECACA] bg-[#FEF2F2] hover:bg-[#FEE2E2] text-[#DC2626] text-[12px] font-medium inline-flex items-center gap-1.5 transition-colors duration-120"
                      >
                        <Trash2 className="w-[12.5px] h-[12.5px]" strokeWidth={1.75} />
                        <span>清除 Token</span>
                      </button>
                    )}
                  </div>
                )}
              </div>
            </div>
          </section>

          {/* Section 2: 每日提醒与工作习惯 */}
          <section className="flex flex-col gap-1">
            <h2 className="text-[11.5px] font-medium text-[#71717A] px-1">每日提醒与工作习惯</h2>
            <div className="surface-card rounded-[12px] divide-y divide-[rgba(24,24,27,0.06)]">
              {/* Normal Daily Target */}
              <div className="px-4 py-[6px] flex items-center justify-between gap-4">
                <span className="text-[13px] font-medium text-[#18181B]">不加班工时目标</span>
                <div className="flex items-center gap-2 shrink-0">
                  <div className="inline-flex items-center rounded-[7px] border border-[#E6E5E0] bg-white overflow-hidden">
                    <button
                      type="button"
                      aria-label="减少不加班工时目标"
                      disabled={dailyTargetHours <= 1}
                      onClick={() =>
                        setDailyTargetHours((v) => Math.max(1, Math.round((v - 0.5) * 10) / 10))
                      }
                      className="w-[26px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] disabled:opacity-35 transition-colors duration-120"
                    >
                      <Minus className="w-[12px] h-[12px]" strokeWidth={2} />
                    </button>
                    <span className="w-[40px] h-[26px] flex items-center justify-center border-x border-[#E6E5E0] font-mono-num tabular-nums text-[12.5px] font-medium text-[#18181B]">
                      {Number.isInteger(dailyTargetHours)
                        ? dailyTargetHours
                        : dailyTargetHours.toFixed(1)}
                    </span>
                    <button
                      type="button"
                      data-testid="target-hours-inc"
                      aria-label="增加不加班工时目标"
                      disabled={dailyTargetHours >= 16}
                      onClick={() =>
                        setDailyTargetHours((v) => Math.min(16, Math.round((v + 0.5) * 10) / 10))
                      }
                      className="w-[26px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] disabled:opacity-35 transition-colors duration-120"
                    >
                      <Plus className="w-[12px] h-[12px]" strokeWidth={2} />
                    </button>
                  </div>
                  <span className="text-[12px] text-[#71717A]">小时</span>
                </div>
              </div>

              {/* Overtime Target */}
              <div className="px-4 py-[6px] flex items-center justify-between gap-4">
                <span className="text-[13px] font-medium text-[#18181B]">加班工时目标</span>
                <div className="flex items-center gap-2 shrink-0">
                  <div className="inline-flex items-center rounded-[7px] border border-[#E6E5E0] bg-white overflow-hidden">
                    <button
                      type="button"
                      aria-label="减少加班工时目标"
                      disabled={overtimeTargetHours <= 1}
                      onClick={() =>
                        setOvertimeTargetHours((v) => Math.max(1, Math.round((v - 0.5) * 10) / 10))
                      }
                      className="w-[26px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] disabled:opacity-35 transition-colors duration-120"
                    >
                      <Minus className="w-[12px] h-[12px]" strokeWidth={2} />
                    </button>
                    <span className="w-[40px] h-[26px] flex items-center justify-center border-x border-[#E6E5E0] font-mono-num tabular-nums text-[12.5px] font-medium text-[#18181B]">
                      {Number.isInteger(overtimeTargetHours)
                        ? overtimeTargetHours
                        : overtimeTargetHours.toFixed(1)}
                    </span>
                    <button
                      type="button"
                      data-testid="overtime-hours-inc"
                      aria-label="增加加班工时目标"
                      disabled={overtimeTargetHours >= 24}
                      onClick={() =>
                        setOvertimeTargetHours((v) =>
                          Math.min(24, Math.round((v + 0.5) * 10) / 10),
                        )
                      }
                      className="w-[26px] h-[26px] flex items-center justify-center text-[#52525B] hover:bg-[#F4F4F1] hover:text-[#18181B] disabled:opacity-35 transition-colors duration-120"
                    >
                      <Plus className="w-[12px] h-[12px]" strokeWidth={2} />
                    </button>
                  </div>
                  <span className="text-[12px] text-[#71717A]">小时</span>
                </div>
              </div>

              {/* Reminder enabled + Test Reminder inline */}
              <div className="px-4 py-[6px] flex items-center justify-between gap-4">
                <span className="text-[13px] font-medium text-[#18181B]">开启每日提醒</span>
                <div className="flex items-center gap-2.5 shrink-0">
                  <button
                    type="button"
                    onClick={handleTestReminder}
                    className="h-[25px] px-2.5 rounded-[6px] border border-[#E6E5E0] bg-white hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[11.5px] font-medium inline-flex items-center gap-1 transition-colors duration-120"
                  >
                    <Bell className="w-[12px] h-[12px] text-[#71717A]" strokeWidth={1.75} />
                    <span>{reminderSent ? '已发送' : '测试提醒'}</span>
                  </button>
                  <span aria-hidden="true" className="h-[14px] w-px bg-[#E6E5E0]" />
                  <ToggleSwitch
                    checked={reminderEnabled}
                    onChange={setReminderEnabled}
                    ariaLabel="开启每日提醒"
                  />
                </div>
              </div>

              {/* Reminder times */}
              <div className="px-4 py-[6px] flex items-center justify-between gap-3 flex-wrap">
                <div className="flex items-center gap-2 flex-wrap min-w-0">
                  <span className="text-[13px] font-medium text-[#18181B] shrink-0 mr-1">
                    提醒时间
                  </span>
                  {reminderTimes.length === 0 ? (
                    <span className="text-[12px] text-[#A1A1AA]">未设置</span>
                  ) : (
                    reminderTimes.map((time) => (
                      <span
                        key={time}
                        className="inline-flex items-center gap-1 h-[24px] pl-2 pr-1 rounded-[5px] bg-[#F4F4F5] border border-[#E4E4E7] font-mono-num text-[12px] text-[#18181B]"
                      >
                        {time}
                        <button
                          type="button"
                          aria-label={`移除提醒时间 ${time}`}
                          onClick={() => handleRemoveTime(time)}
                          className="w-[15px] h-[15px] rounded-[3px] flex items-center justify-center text-[#71717A] hover:text-[#18181B] hover:bg-[#E4E4E7]"
                        >
                          <X className="w-[11px] h-[11px]" strokeWidth={2} />
                        </button>
                      </span>
                    ))
                  )}
                </div>

                <div className="flex items-center gap-1.5 shrink-0">
                  <input
                    type="text"
                    data-testid="reminder-time-input"
                    inputMode="numeric"
                    maxLength={5}
                    value={newTime}
                    onChange={(e) => {
                      setNewTime(e.target.value);
                      if (timeInputError) setTimeInputError(null);
                    }}
                    onKeyDown={(e) => {
                      if (e.key === 'Enter') {
                        e.preventDefault();
                        handleAddTime();
                      }
                    }}
                    placeholder="18:00"
                    className="w-[70px] h-[25px] px-2 rounded-[6px] bg-white border border-[#E6E5E0] font-mono-num tabular-nums text-[12px] text-[#18181B] text-center placeholder:text-[#A1A1AA] focus:border-[#18181B]/45 focus:outline-none"
                  />
                  <button
                    type="button"
                    data-testid="reminder-time-add"
                    onClick={handleAddTime}
                    className="h-[25px] px-2 rounded-[6px] border border-[#E6E5E0] bg-white hover:bg-[#F4F4F1] text-[#18181B] text-[12px] font-medium inline-flex items-center gap-1 transition-colors duration-120"
                  >
                    <Plus className="w-[12px] h-[12px]" strokeWidth={2} />
                    <span>添加</span>
                  </button>
                </div>
                {timeInputError && (
                  <p className="w-full text-[11.5px] text-[#DC2626] -mt-1">{timeInputError}</p>
                )}
              </div>

              {/* Skip weekends & holidays */}
              <div className="px-4 py-[7px] flex items-center justify-between gap-4">
                <span className="text-[13px] font-medium text-[#18181B]">跳过周末与法定节假日</span>
                <ToggleSwitch
                  checked={workdaysOnly}
                  onChange={setWorkdaysOnly}
                  ariaLabel="跳过周末与法定节假日"
                />
              </div>

              {/* Auto launch */}
              <div className="px-4 py-[7px] flex items-center justify-between gap-4">
                <span className="text-[13px] font-medium text-[#18181B]">开机自动启动</span>
                <ToggleSwitch
                  checked={autoLaunch}
                  onChange={setAutoLaunch}
                  ariaLabel="开机自动启动"
                />
              </div>
            </div>
          </section>

          {/* Section 3: AI 与 MCP */}
          <section className="flex flex-col gap-1">
            <h2 className="text-[11.5px] font-medium text-[#71717A] px-1">AI 与 MCP</h2>
            <div className="surface-card rounded-[12px] divide-y divide-[rgba(24,24,27,0.06)]">
              <div className="px-4 py-[7px] flex items-center justify-between gap-4">
                <div className="flex items-center gap-2 min-w-0">
                  <span className="text-[13px] font-medium text-[#18181B]">本地 MCP 服务</span>
                  {mcpBusy ? (
                    <Loader2 className="w-[12.5px] h-[12.5px] animate-spin text-[#71717A]" />
                  ) : mcpStatus?.running ? (
                    <span className="inline-flex items-center gap-1 h-[19px] px-1.5 rounded-full bg-[#F0FAF5] border border-[#CBEAD9] text-[10.5px] font-medium text-[#176B46]">
                      <span className="w-[5px] h-[5px] rounded-full bg-[#1B9962]" />
                      运行中
                    </span>
                  ) : mcpStatus?.error ? (
                    <span className="inline-flex items-center gap-1 h-[19px] px-1.5 rounded-full bg-[#FEF2F2] border border-[#FECACA] text-[10.5px] font-medium text-[#DC2626] truncate max-w-[200px]">
                      {mcpStatus.error}
                    </span>
                  ) : (
                    <span className="text-[11.5px] text-[#A1A1AA]">已关闭</span>
                  )}
                </div>
                <ToggleSwitch
                  checked={Boolean(mcpStatus?.enabled)}
                  onChange={(next) => void handleToggleMCP(next)}
                  ariaLabel="开启本地 MCP 服务"
                />
              </div>

              {mcpStatus?.enabled && mcpStatus?.running && (
                <div className="px-4 py-[7px] flex flex-col gap-2">
                  <div className="flex items-center justify-between gap-2 flex-wrap">
                    <code className="font-mono-num text-[12px] text-[#3F3F46] bg-[#F4F4F1] border border-[rgba(24,24,27,0.07)] px-2 py-[3px] rounded-[6px] select-all">
                      {mcpStatus.endpoint}
                    </code>
                    <div className="flex items-center gap-1.5 shrink-0">
                      <button
                        type="button"
                        data-testid="mcp-copy-config"
                        onClick={() => void handleCopyMCPConfig()}
                        className="h-[26px] px-2.5 rounded-[6px] border border-[#E6E5E0] bg-white hover:bg-[#F4F4F1] text-[#18181B] text-[11.5px] font-medium inline-flex items-center gap-1 transition-colors"
                      >
                        {mcpCopied ? (
                          <CheckCircle2 className="w-[12px] h-[12px] text-[#1B9962]" strokeWidth={2} />
                        ) : (
                          <Copy className="w-[12px] h-[12px] text-[#71717A]" strokeWidth={1.75} />
                        )}
                        <span>{mcpCopied ? '已复制' : '复制配置'}</span>
                      </button>
                      <button
                        type="button"
                        data-testid="mcp-sync-clients"
                        disabled={mcpBusy}
                        onClick={() => void handleSyncMCP()}
                        className="h-[26px] px-2.5 rounded-[6px] border border-[#E6E5E0] bg-white hover:bg-[#F4F4F1] text-[#52525B] hover:text-[#18181B] text-[11.5px] font-medium inline-flex items-center gap-1 disabled:opacity-50 transition-colors"
                      >
                        <RefreshCw
                          className={`w-[11.5px] h-[11.5px] ${mcpBusy ? 'animate-spin' : ''}`}
                          strokeWidth={1.8}
                        />
                        <span>重新同步</span>
                      </button>
                    </div>
                  </div>

                  {mcpStatus.connectedClients && mcpStatus.connectedClients.length > 0 && (
                    <div
                      className="flex items-center gap-1.5 flex-wrap"
                      data-testid="mcp-connected-clients"
                    >
                      <span className="text-[11px] text-[#71717A] mr-0.5">已连接</span>
                      {mcpStatus.connectedClients.map((c) => {
                        const titleText = `${c.rawName || c.name}${c.version ? ` v${c.version}` : ''}`;
                        return (
                          <span
                            key={c.name}
                            title={titleText}
                            className="inline-flex items-center gap-1.5 h-[20px] px-2 rounded-[5px] border bg-[#F0FAF5] border-[#CBEAD9] text-[11px] font-medium text-[#176B46]"
                          >
                            <span className="w-[5px] h-[5px] rounded-full bg-[#1B9962] shrink-0" />
                            <span>{c.name}</span>
                            {c.sessions && c.sessions > 1 && (
                              <span className="font-mono-num text-[10px] text-[#176B46]/80">
                                ×{c.sessions}
                              </span>
                            )}
                          </span>
                        );
                      })}
                    </div>
                  )}

                  {mcpSyncNote && (
                    <div className="text-[11px] text-[#71717A]" data-testid="mcp-sync-note">
                      {mcpSyncNote}
                    </div>
                  )}

                  {mcpStatus.syncedClients?.some((c) => c.status === 'error') && (
                    <div className="flex flex-col gap-1" data-testid="mcp-sync-errors">
                      {mcpStatus.syncedClients
                        .filter((c) => c.status === 'error')
                        .map((c) => (
                          <div
                            key={c.path}
                            className="text-[11px] text-[#DC2626] flex items-center gap-1"
                            title={c.path}
                          >
                            <AlertCircle className="w-[11.5px] h-[11.5px] shrink-0" strokeWidth={1.9} />
                            <span className="truncate">
                              {c.name} 同步失败：{c.error || '未知错误'}
                            </span>
                          </div>
                        ))}
                    </div>
                  )}
                </div>
              )}
            </div>
          </section>
        </div>
      </div>

      {/* Solid Opaque Sticky Save Bar */}
      <div className="shrink-0 border-t border-black/[0.07] bg-[#F5F5F3] px-6 py-2">
        <div className="mx-auto w-full max-w-[660px] flex items-center justify-between gap-3">
          <div className="text-[12px]">
            {saveError ? (
              <span className="text-[#DC2626]">{saveError}</span>
            ) : saveMessage ? (
              <span className="text-[#176B46] inline-flex items-center gap-1">
                <CheckCircle2 className="w-[13px] h-[13px]" strokeWidth={1.75} />
                {saveMessage}
              </span>
            ) : isDirty ? (
              <span className="text-[#9F5E10]">有未保存的更改</span>
            ) : (
              <span className="text-[#A1A1AA]">已保存</span>
            )}
          </div>

          <div className="flex items-center gap-2">
            {isDirty && (
              <button
                type="button"
                disabled={saving}
                onClick={handleReset}
                className="h-[30px] px-2.5 rounded-[6px] text-[#71717A] hover:text-[#18181B] hover:bg-[#ECEBE6]/70 text-[12px] font-medium transition-colors duration-120"
              >
                放弃修改
              </button>
            )}
            <button
              type="button"
              disabled={!isDirty || saving}
              onClick={handleSave}
              className="h-[30px] px-3.5 rounded-[6px] bg-[#18181B] hover:bg-[#27272A] text-white text-[12px] font-medium inline-flex items-center gap-1.5 disabled:bg-zinc-200/80 disabled:text-zinc-400 disabled:hover:bg-zinc-200/80 disabled:cursor-not-allowed transition-colors duration-120"
            >
              {saving && <Loader2 className="w-[13px] h-[13px] animate-spin" />}
              <span>保存设置</span>
            </button>
          </div>
        </div>
      </div>
    </div>
  );
};
