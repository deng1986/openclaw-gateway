#!/usr/bin/env bash
# Seed 50 diverse multi-turn sessions for stress testing.
# Each session: 5-8 rounds of conversation via /debug/simulate.
# Usage: ./scripts/seed-sessions.sh [host]
set -euo pipefail

HOST="${1:-127.0.0.1:18082}"
BASE="http://$HOST/debug/simulate"
SLEEP=2  # seconds between messages to avoid rate limiting

# --- 50 diverse topics as "key|round1|round2|round3|round4|round5|round6|round7" ---
TOPICS=(
  "tech_ai|解释一下Transformer架构的核心原理|自注意力机制和CNN/RNN相比有什么优势？|Transformer在除了NLP之外还有哪些应用？|训练大语言模型需要什么硬件配置？|量化技术如何降低LLM的推理成本？"
  "tech_cloud|什么是Serverless架构，适合什么场景？|对比AWS Lambda和阿里云函数计算的差异|Serverless函数的冷启动问题如何优化？|单体应用迁移到微服务的步骤是什么？|Kubernetes中Pod和Service的区别是什么？"
  "tech_rust|Rust语言的所有权系统如何解决内存安全问题？|为什么Linux内核开始接受Rust代码？|Rust的async/await和Go的goroutine有什么不同？"
  "tech_web3|区块链的共识机制有哪些类型？|PoW和PoS的能源消耗对比如何？|智能合约的常见安全漏洞有哪些？|Layer2方案如何解决以太坊的可扩展性问题？"
  "tech_iot|MQTT协议为什么适合物联网场景？|边缘计算和云计算在IoT中如何分工？|ESP32相比Arduino有什么优势？|智能家居的安全隐患有哪些？"
  "biz_startup|创业公司如何在第一年控制现金流？|MVP产品的定义和迭代策略是什么？|天使轮和种子轮融资有什么区别？|如何制定合适的股权分配方案？"
  "biz_marketing|内容营销和传统广告的ROI如何对比？|SEO优化的核心要素有哪些？|如何利用数据分析优化获客渠道？|KOL营销的选人策略和效果评估"
  "biz_pm|如何制定一个季度的产品路线图？|OKR和KPI在互联网团队中的应用差异|如何评估一个功能需求是否值得做？|跨部门协作中产品经理如何推动进度？"
  "biz_remote|远程团队如何建立高效的沟通机制？|时区差异大的团队如何进行每日站会？|远程办公中如何保证代码质量？|异步沟通和同步沟通的比例如何把握？"
  "biz_trends|2025年AI行业最值得关注的趋势有哪些？|AI对传统客服行业的影响有多大？|RAG技术在企业知识库中的应用前景|多模态模型会给哪些行业带来变革？"
  "life_cook|红烧肉的正宗做法步骤是什么？|如何挑选适合做红烧肉的五花肉？|替代酱油的低钠调味方案有哪些？|家常菜中如何掌握火候的控制？"
  "life_fitness|HIIT和LISS减脂效果的对比分析|健身新手如何制定三个月的训练计划？|蛋白质摄入量和肌肉增长的关系|空腹有氧和餐后有氧哪个更有效？"
  "life_sleep|如何改善慢性失眠的睡眠质量？|褪黑素长期使用安全吗？|蓝光对入睡影响的科学依据|冥想和正念对改善睡眠有帮助吗？"
  "life_travel|云南大理7天自驾游路线推荐|去日本京都赏枫的最佳时间是几月？|背包客在欧洲如何节省住宿费用？|第一次去冰岛需要准备哪些装备？"
  "life_finance|基金定投的策略和止盈方法|ETF和主动管理基金费用率对比|怎么给家庭配置保险才合理？|A股打新规则的最新变化说明"
  "edu_python|Python中装饰器的实现原理是什么？|迭代器和生成器的区别和应用场景|异步编程中async/await的执行流程|如何用pytest编写高效的测试用例？"
  "edu_math|线性代数中特征值和特征向量的几何意义|梯度下降法的几种变体及优缺点|贝叶斯定理在实际业务中的应用案例|蒙特卡洛方法的原理和模拟实例"
  "edu_english|如何突破英语听力的瓶颈？|影子跟读法学习口语的具体步骤|商务英语邮件的写作规范和常用句式|雅思写作Task2的高分框架模板"
  "edu_career|转行到AI领域需要学习哪些基础？|技术面试中系统设计题的答题框架|如何选择适合自己的开源项目贡献？|应届生大厂和小公司的选择权衡"
  "edu_child|如何培养小学生的数学兴趣？|编程启蒙应该从几岁开始？|正面管教的核心理念和实操方法|如何帮助孩子建立良好的阅读习惯？"
  "creative_writing|如何构建一个让人印象深刻的小说世界观？|悬疑小说中线索铺设的技巧|人物对话如何写得自然不做作？|短篇小说和长篇小说的结构差异"
  "creative_design|UI设计中色彩搭配的基本原则|移动端和桌面端导航设计的差异|如何设计一个高转化率的着陆页？|设计系统对团队效率的提升有多大？"
  "creative_music|如何用DAW制作一首完整的电子音乐？|吉他初学者每天应该练什么内容？|和弦进行的常用套路和情感表达|音乐制作中混音和母带的区别"
  "creative_video|短视频开头如何在前3秒抓住观众？|VLOG拍摄需要的基本设备清单|视频剪辑中节奏感的把握技巧|影片调色的基本流程和工具选择"
  "creative_aiart|Stable Diffusion的Prompt工程技巧|LoRA模型训练需要多少张图片？|AI生成图片的版权归属怎么界定？|ControlNet如何精确控制生成结果？"
  "history_song|宋朝的商业繁荣程度有多高？|交子的出现对世界经济有什么影响？|宋代科举制度与唐代的主要差异|如果宋朝没有灭亡会怎样？"
  "history_rome|罗马共和国是如何过渡到帝国的？|凯撒被刺的真正原因是什么？|罗马道路系统对帝国统治的意义|对比罗马和汉朝的军事组织特点"
  "history_ww2|诺曼底登陆的战略意义和战术细节|中途岛海战为什么是太平洋战争转折点？|如果德国先研制出原子弹会怎样？|战后马歇尔计划对欧洲重建的影响"
  "history_ming|郑和下西洋的真正目的是什么？|明朝海禁政策的经济影响分析|张居正改革为什么最终失败？|对比明朝和同时期欧洲的科技差距"
  "history_coldwar|古巴导弹危机中双方的博弈策略|柏林墙倒塌的社会经济背景|太空竞赛对民用科技的推动有多大？|冷战时期的文化输出和意识形态对抗"
  "geo_china|为什么南方比北方更早发展商品经济？|中国高铁网络的规划和经济效益分析|青藏铁路建设面临的工程挑战|粤港澳大湾区的产业结构协同"
  "geo_world|新加坡为什么能从渔村变成金融中心？|荷兰围海造田的历史和经验|硅谷创新生态的形成和维持机制|中东国家如何推动经济多元化？"
  "geo_climate|碳中和目标的实现路径和主要挑战|碳交易市场的运作机制和价格形成|中国光伏产业在全球的竞争优势|氢能源在交通领域的应用前景"
  "geo_urban|为什么中国城市普遍存在交通拥堵？|TOD模式在中国的实践和成效|智慧城市需要哪些核心技术支撑？|城市热岛效应的成因和缓解措施"
  "geo_food|中国八大菜系的特点和代表菜|日料为什么能被列入世界非遗？|发酵食品在不同文化中的角色|分子料理的基本原理和应用"
  "health_nutrition|间歇性断食的科学依据和实操指南|生酮饮食和低碳饮食的区别和选择|肠道菌群如何影响整体健康？|超级加工食品对健康的危害有多大？"
  "health_mental|如何识别和应对职场倦怠？|认知行为疗法的基本原理和自助技巧|正念减压和冥想对焦虑的缓解|社交媒体的使用和抑郁的相关性"
  "health_sport|长跑训练中如何避免膝关节损伤？|力量训练和有氧训练应该如何搭配？|运动补剂（蛋白粉、肌酸）的科普|如何制定适合自己的马拉松训练计划？"
  "health_disease|2型糖尿病可以通过生活方式逆转吗？|高血压的非药物治疗有哪些有效方法？|癌症早期筛查到底有什么意义？|疫苗开发的流程和mRNA技术的前景"
  "health_longevity|延缓衰老的科学研究有哪些突破？|热量限制真的能延长寿命吗？|蓝区长寿人群的生活方式有什么共同点？|衰老细胞清除技术senolytics的进展"
  "code_react|React Server Components解决了什么问题？|Next.js和Remix框架的优势对比|React状态管理方案的选择标准|如何优化React应用的首屏加载速度？"
  "code_sysdesign|短链接系统的设计思路和容量估算|秒杀系统的架构设计和技术选型|Redis在缓存系统中的最佳实践|分布式事务的常见解决方案对比"
  "code_security|OWASP Top 10中最容易被忽视的漏洞|SQL注入的防御和参数化查询|JWT令牌的安全使用规范和常见误区|零信任架构在微服务中的应用"
  "code_devops|Git分支管理策略的选型和工作流|CI/CD流水线的设计和优化实践|灰度发布和蓝绿部署的选择标准|可观测性的三大支柱：日志指标链路"
  "code_aieng|向量数据库的选择和性能对比|RAG系统中分块策略对效果的影响|AI应用的Prompt管理最佳实践|LangChain和LlamaIndex的适用场景对比"
  "game_history|电子游戏发展史中最重要的创新有哪些？|任天堂为什么能持续引领游戏行业？|开放世界游戏的设计挑战和解决方案|独立游戏如何在市场中脱颖而出？"
  "film_analysis|为什么诺兰的电影叙事结构如此独特？|动画电影中分镜设计的原则与技巧|中国科幻电影的崛起和面临的挑战|什么样的电影背景音乐能够称为经典？"
  "music_theory|古典音乐和流行音乐的和声结构差异|爵士乐即兴演奏的基本方法和技巧|电子音乐中音色设计的原理和流程|为什么某些和弦进行听起来很"流行"？"
  "philosophy_ai|人工智能会有意识吗？哲学层面如何定义？|中文房间思想实验对强AI的挑战|技术奇点论的主要论据和反对意见|AI伦理中的公平性如何量化和保证？"
  "sci_space|韦伯望远镜带来了哪些新的天文发现？|人类移民火星面临的最大挑战是什么？|暗物质的探测方法最近的进展|引力波天文学如何改变我们对宇宙的认识？"
)

total=${#TOPICS[@]}
echo "🌱 Seeding $total sessions (5-8 rounds each)..."
echo "   Target: $BASE"
echo ""

seeded=0
for entry in "${TOPICS[@]}"; do
    IFS='|' read -r key round1 round2 round3 round4 round5 round6 round7 <<< "$entry"
    rounds=("$round1" "$round2" "$round3" "$round4" "$round5")
    [ -n "${round6:-}" ] && rounds+=("$round6")
    [ -n "${round7:-}" ] && rounds+=("$round7")

    ((seeded++))
    printf "[%2d/%2d] %s (%d rounds): " "$seeded" "$total" "$key" "${#rounds[@]}"

    for i in "${!rounds[@]}"; do
        text="${rounds[$i]}"
        resp=$(curl -sfX POST "$BASE" \
            -d "{\"key\":\"$key\",\"text\":\"$text\"}" 2>/dev/null) || true

        if echo "$resp" | python3 -c "import sys,json; d=json.load(sys.stdin); exit(0 if d.get('reply','') else 1)" 2>/dev/null; then
            printf "R$((i+1)) "
        else
            printf "❌R$((i+1)) "
        fi

        # Sleep between rounds within a session, but not after the last round
        if [ "$i" -lt $((${#rounds[@]} - 1)) ]; then
            sleep "$SLEEP"
        fi
    done
    echo ""

    # Brief pause between sessions
    [ "$seeded" -lt "$total" ] && sleep 1
done

echo ""
echo "--- Seed complete ---"
echo "Verifying with /gw list..."

RESULT=$(curl -sfX POST "$BASE" -d '{"text":"/gw list"}' 2>/dev/null) || true
COUNT=$(echo "$RESULT" | python3 -c "
import sys, json
d = json.load(sys.stdin)
card = json.loads(d['reply'])
for e in card.get('elements', []):
    t = e.get('text', {}).get('content', '')
    if '共' in t and '个' in t:
        # Header: 会话列表 (共 N 个)
        import re
        m = re.search(r'共 (\d+) 个', t)
        if m: print(m.group(1)); exit(0)
# Fallback: count session entries
count = 0
for e in card.get('elements', []):
    t = e.get('text', {}).get('content', '')
    if t.startswith('● ') or t.startswith('**'):
        count += 1
print(count)
" 2>/dev/null) || echo "?"

echo "Sessions visible in /gw list: $COUNT"
echo "Seeded: $seeded"
