import { render, screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import type { OperationResource } from '../../../api';
import { I18nProvider, LOCALE_STORAGE_KEY } from '../../../i18n';
import { CONTRACT_EXAMPLES_USED_BY_MOCKS } from '../../../mocks/data';
import { OperationBanner } from '../OperationBanner';

type StepStatus = OperationResource['steps'][number]['status'];

// Every step name the server creates (TestOperations_EveryCreatedStepHasAdminWords
// in internal/operations keeps this list honest), with its words in each language.
const SERVER_STEPS: [name: string, zh: string, en: string][] = [
  ['agent_policy', '節點政策下發與確認', 'Node policy delivered and acknowledged'],
  [
    'netbird_route_readback',
    'NetBird 路由設定與讀回驗證',
    'NetBird routes set and read back',
  ],
  ['data_path_probe', '資料路徑與隔離探測', 'Data path and isolation probe'],
  [
    'netbird_identity_cleanup',
    '已移除節點的 NetBird 設定金鑰與對等節點',
    "Node's NetBird setup keys and peer removed",
  ],
  ['netbird_setup', '已為節點準備 NetBird 設定', 'NetBird setup prepared for the node'],
  [
    'peer_readback',
    '已找到並讀回節點的 NetBird 對等節點',
    "Node's NetBird peer found and read back",
  ],
  [
    'node_policy',
    '節點已套用設定並回報就緒',
    'Node applied its settings and reported ready',
  ],
  ['netbird', '已更新 NetBird 存取', 'NetBird access updated'],
  ['nodes', '已更新出口節點', 'Exit nodes updated'],
  [
    'desired_state_compile',
    '已將政策編譯為各節點的設定',
    "Policy compiled into each node's settings",
  ],
  ['dns_document', '已建立解析器文件', 'Resolver document built'],
  ['dns_feed_refresh', '已下載並檢查威脅名單', 'Threat feed downloaded and checked'],
  ['snapshot', '已選定要更新的節點', 'Nodes to update chosen'],
  ['targets', '所有選定節點已完成更新', 'Every chosen node finished its update'],
  ['attempts', '已重試失敗的節點', 'Failed nodes tried again'],
  ['verify', '已檢查版本簽章與檔案', 'Release signature and files checked'],
  ['fresh_observation', '節點已在還原後回報', 'Node reported in after the restore'],
  ['provider', '付款服務商已建立結帳頁面', 'Payment provider created the checkout page'],
];

const STATUS_WORDS: [status: StepStatus, zh: string, en: string][] = [
  ['pending', '等待中', 'Waiting'],
  ['running', '處理中', 'In progress'],
  ['succeeded', '已完成', 'Done'],
  ['failed', '未完成', 'Failed'],
  ['not_required', '不需要', 'Not needed'],
  ['cancelled', '已取消', 'Cancelled'],
];

// Steps take the six statuses in turn, so every status shows at least twice.
function statusAt(index: number): [status: StepStatus, zh: string, en: string] {
  const row = STATUS_WORDS[index % STATUS_WORDS.length];
  if (!row) throw new Error(`no status for step ${index}`);
  return row;
}

function adminOperation(): OperationResource {
  const op = structuredClone(CONTRACT_EXAMPLES_USED_BY_MOCKS.Operation);
  // A finished operation, so the banner does not poll during the test.
  op.status = 'failed';
  op.steps = SERVER_STEPS.map(([name], index) => {
    const status = statusAt(index)[0];
    return {
      name,
      status,
      required: status !== 'not_required',
      observed_at: null,
      error_code: status === 'failed' ? 'DEPENDENCY_UNAVAILABLE' : null,
      message: status === 'failed' ? 'netbird_unreachable' : null,
    };
  });
  return op;
}

describe('admin operation step words', () => {
  it.each([
    ['zh-TW', 1],
    ['en', 2],
  ] as const)(
    'names every server step and its status in %s and keeps the diagnostic',
    (locale, column) => {
      window.localStorage.setItem(LOCALE_STORAGE_KEY, locale);
      render(
        <I18nProvider>
          <OperationBanner operation={adminOperation()} scope="admin" />
        </I18nProvider>,
      );
      SERVER_STEPS.forEach((row, index) => {
        const name = row[0];
        const status = statusAt(index);
        const item = screen.getByTestId(`op-step-${name}`);
        expect(item).toHaveAttribute('data-step-status', status[0]);
        const diagnostic =
          status[0] === 'failed' ? 'DEPENDENCY_UNAVAILABLE: netbird_unreachable' : '';
        // Badge, then the step in words, then any diagnostic: no raw step
        // name or status code in between.
        const words = column === 1 ? status[1] + row[1] : status[2] + row[2];
        expect(item.textContent).toBe(words + diagnostic);
      });
    },
  );

  it('shows a step it has no words for by its name, as before', () => {
    const op = adminOperation();
    op.steps = [
      {
        name: 'future_step',
        status: 'pending',
        required: true,
        observed_at: null,
        error_code: null,
        message: null,
      },
    ];
    render(
      <I18nProvider>
        <OperationBanner operation={op} scope="admin" />
      </I18nProvider>,
    );
    expect(screen.getByTestId('op-step-future_step').textContent).toBe(
      '等待中future_step',
    );
  });
});
