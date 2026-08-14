<script setup>
import { ref } from 'vue'
import { SUPPORT_EMAIL } from '../config'

// 条目内容对齐 docs/consensus.md 的 CDK 规则、售后规则、分发与更新约定
const faqs = [
  {
    q: '如何激活软件？',
    a: '支付成功后，激活码（CDK）会展示在结果页，并发送到你的邮箱。打开应用，在「激活」入口输入激活码，联网验证通过即可解锁全部功能。'
  },
  {
    q: '一个激活码可以激活几台设备？',
    a: '每个产品会标注该激活码的可激活次数，通常为 2 台设备。如需更换设备，请先联系我们解绑旧设备，再用原激活码重新激活。'
  },
  {
    q: '换电脑或重装系统后怎么办？',
    a: '凭购买邮箱 + 订单号联系支持，我们人工解绑旧设备后，你用原激活码在新设备上重新激活即可。'
  },
  {
    q: '激活码丢了，怎么找回？',
    a: '凭购买邮箱 + 订单号联系支持即可人工找回。建议将激活邮件归档保存。'
  },
  {
    q: '支持退款吗？',
    a: '激活码激活后不支持退款。购买前请先下载免费试用版，确认符合需求。特殊情况可联系支持处理。'
  },
  {
    q: '提供发票吗？',
    a: '暂不提供发票。'
  },
  {
    q: '安装时提示 SmartScreen 警告，安全吗？',
    a: '安装包来自本站官方渠道。软件暂未购买代码签名证书，Windows SmartScreen 可能弹出警告，点击「更多信息」→「仍要运行」即可继续安装。'
  },
  {
    q: '软件如何更新？',
    a: '应用启动时会自动检查新版本并弹窗提示，下载后覆盖安装即可完成更新。我们不会在后台静默更新你的软件。'
  },
  {
    q: '支持哪些平台？',
    a: '目前支持 Windows 10/11，macOS 版正在筹备中。'
  }
]

const openIndex = ref(null)

const toggle = (index) => {
  openIndex.value = openIndex.value === index ? null : index
}
</script>

<template>
  <section class="faq">
    <div class="container narrow">
      <h1>常见问题</h1>

      <ul class="list">
        <li v-for="(item, index) in faqs" :key="item.q" class="item">
          <button
            class="question"
            :aria-expanded="openIndex === index"
            :aria-controls="`faq-panel-${index}`"
            @click="toggle(index)"
          >
            <span>{{ item.q }}</span>
            <span class="icon" :class="{ open: openIndex === index }" aria-hidden="true"></span>
          </button>
          <div :id="`faq-panel-${index}`" class="answer" :class="{ open: openIndex === index }">
            <div class="answer-inner">
              <p>{{ item.a }}</p>
            </div>
          </div>
        </li>
      </ul>

      <!-- 没有找到答案：唯一支持渠道为邮件（共识第 6 节） -->
      <div class="contact">
        <h2>没有找到答案？</h2>
        <p>
          发邮件至
          <a :href="`mailto:${SUPPORT_EMAIL}`">{{ SUPPORT_EMAIL }}</a>
          ，附上订单号可更快获得处理。
        </p>
      </div>
    </div>
  </section>
</template>

<style scoped>
.faq {
  padding: 80px 24px 120px;
}

.container.narrow {
  max-width: 680px;
}

h1 {
  font-size: 44px;
  font-weight: 700;
  letter-spacing: -0.02em;
  text-align: center;
}

.list {
  margin-top: 48px;
  list-style: none;
}

.item {
  border-bottom: 1px solid rgba(0, 0, 0, 0.08);
}

.item:first-child {
  border-top: 1px solid rgba(0, 0, 0, 0.08);
}

.question {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  width: 100%;
  padding: 22px 4px;
  background: none;
  border: none;
  font-family: inherit;
  font-size: 18px;
  font-weight: 600;
  color: var(--text-primary);
  text-align: left;
  cursor: pointer;
}

.question:hover {
  color: var(--accent);
}

/* 加号图标，展开时旋转 45 度 */
.icon {
  position: relative;
  width: 14px;
  height: 14px;
  flex-shrink: 0;
  transition: transform 0.25s ease;
}

.icon::before,
.icon::after {
  content: '';
  position: absolute;
  background: currentColor;
  border-radius: 1px;
}

.icon::before {
  top: 6px;
  left: 0;
  width: 14px;
  height: 2px;
}

.icon::after {
  top: 0;
  left: 6px;
  width: 2px;
  height: 14px;
}

.icon.open {
  transform: rotate(45deg);
}

/* grid-rows 0fr → 1fr 实现高度自适应的展开动画 */
.answer {
  display: grid;
  grid-template-rows: 0fr;
  transition: grid-template-rows 0.25s ease;
}

.answer.open {
  grid-template-rows: 1fr;
}

.answer-inner {
  overflow: hidden;
}

.answer p {
  padding: 0 4px 22px;
  font-size: 16px;
  color: var(--text-secondary);
}

.contact {
  margin-top: 56px;
  padding: 32px;
  border-radius: var(--radius-card);
  background: var(--bg-alt);
  text-align: center;
}

.contact h2 {
  font-size: 22px;
  font-weight: 700;
}

.contact p {
  margin-top: 8px;
  font-size: 15px;
  color: var(--text-secondary);
}

@media (prefers-reduced-motion: reduce) {
  .icon,
  .answer {
    transition: none;
  }
}

@media (max-width: 767px) {
  .faq {
    padding: 48px 16px 72px;
  }

  h1 {
    font-size: 32px;
  }

  .question {
    font-size: 16px;
  }
}
</style>
