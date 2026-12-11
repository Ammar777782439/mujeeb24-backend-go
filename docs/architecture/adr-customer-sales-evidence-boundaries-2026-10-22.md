# ADR — حدود الأدلة التجارية في برمبت Customer Sales

التاريخ: 2026-10-22  
النطاق: `feat/gemini-deepseek`، مسار Customer Sales فقط.  
القرار: تحديث تعليمات النموذج الأولية والنهائية دون تغيير أدوات التنفيذ أو واجهات API.

## السبب
كشفت تجربة محادثة عميل عن إجابة تنفي وجود iPhone رغم وجود عناصر iPhone نشطة في الكتالوج. استُخدم `respond_without_action` دون طلب `evaluate_full_catalog`، مع أن أدلة السياق الجزئية لا تكفي لإثبات الغياب. الملخص والرسائل السابقة لا يصلحان مصدرًا لحقيقة تجارية.

## التعديل
- `CustomerSalesSystemPromptVersion = customer-sales-v16-contextual-reference`: توضيح أن ملخص المحادثة للاسترشاد بنيّة العميل، وأن حقائق المنتجات والأسعار والتوفر تستند إلى أدلة موثوقة؛ وعند نقص الأدلة تطلب قراءة الكتالوج الكاملة إن كانت القدرة معروضة.
- `FinalEvaluationSystemPromptVersion = final-evaluation-v6-contextual-reference`: اختيار قدرة نهائية واحدة بعد اكتمال التقييم، وعدم تعميم غياب عنصر من المرشحين خارج نطاق التغطية.
- `BatchEvaluationSystemPrompt` و`CandidateReductionSystemPromptSuffix` وعقود `JSON Schema` والأدوات والـauthorization والـoutbox لا تتغير.

## حدود الضمان والتحقق
هذه تعليمات للنموذج وليست ضمانًا سلوكيًا؛ يجب لاحقًا اختبار سيناريو الانتقال بين Samsung وiPhone، وادعاءات عدم التوفر والأسعار وغياب المخزون، وتغيير هدف العميل، والمبيعات والتحويل البشري، وGemini/DeepSeek والفشل الاحتياطي. سلامة صياغة Go ونجاح CI لا يثبتان خلو نص `response_text` من ادعاءات تجارية غير مدعومة.

لا يتغير مصدر الحقيقة ولا نموذج الكتالوج ولا بنية Customer Sales أو Merchant Catalog AI.


## Amendment — 2026-12-11: contextual references and topic changes

A further customer-sales defect class was identified: a prior product focus could be treated as if it were the target of a later message even when the customer had moved to another product or topic.

The versioned prompts now make the following distinction explicit:

- The current message is the request for this turn and must be interpreted as a whole.
- Recent messages and the committed summary are chronological conversational context used to resolve genuine references and ellipsis; they do not replace the current request.
- Previous product, offer, and variant references are historical context, not a current selection or retrieval lock.
- No isolated word, pronoun, affirmation, or ordinal expression maps to an entity by fixed rule outside the full conversation.
- A newly named product or topic in the current turn must not be overridden by the previous topic. A message may contain both a follow-up and a new request; interpret both.
- Ask a concise clarification only when multiple materially different interpretations remain after considering the full conversation.

Version changes:
- `customer-sales-v15-evidence-boundaries` → `customer-sales-v16-contextual-reference`
- `batch-evaluation-v2` → `batch-evaluation-v3-contextual-reference`
- `final-evaluation-v5-evidence-boundaries` → `final-evaluation-v6-contextual-reference`

The Batch Evaluation prompt now interprets each batch against the full current request plus chronological conversation context, while returning candidates only from its own batch. Candidate Reduction remains limited to pruning already validated candidates. The standalone Final Evaluation prompt repeats the same contextual-reference boundary because it is an independent stateless decision call. Tool schemas, capability authorization, commercial grounding, and execution boundaries are not changed by this prompt amendment.

No Go keyword router, regex classifier, semantic search, vector index, or deterministic product matcher is introduced.
