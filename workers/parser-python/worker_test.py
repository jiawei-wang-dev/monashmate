import unittest

import worker


class PDFPageBlocksTest(unittest.TestCase):
    def test_pdf_and_docx_strategies_are_independently_versioned(self) -> None:
        self.assertEqual(worker.PDF_PARSER_STRATEGY_VERSION, "pdf-layout-reflow-v2")
        self.assertEqual(worker.DOCX_PARSER_STRATEGY_VERSION, "docx-structure-v1")
        self.assertNotEqual(worker.PDF_PARSER_STRATEGY_VERSION, worker.DOCX_PARSER_STRATEGY_VERSION)
        self.assertEqual(worker.PARSER_WORKER_VERSION, "campus-python-worker-v2")

    def test_rejoins_wrapped_chinese_list_text_and_preserves_page(self) -> None:
        blocks = worker.pdf_page_blocks(
            [
                "2. 台风影响期间非必要不外出，坚决杜绝围观风雨、涉水拍",
                "照、冒险通行等危险行为。",
            ],
            7,
        )

        self.assertEqual(len(blocks), 1)
        self.assertEqual(blocks[0]["type"], "list")
        self.assertEqual(blocks[0]["page"], 7)
        self.assertIn("涉水拍照、冒险通行", blocks[0]["content"])

    def test_preserves_final_chinese_character_and_punctuation(self) -> None:
        blocks = worker.pdf_page_blocks(
            ["学校政策规定中的中文连续文本不能无故丢失最后一个字", "符，中文标点也必须保留。"],
            1,
        )

        self.assertEqual(
            blocks[0]["content"],
            "学校政策规定中的中文连续文本不能无故丢失最后一个字符，中文标点也必须保留。",
        )

    def test_does_not_join_after_terminal_punctuation(self) -> None:
        blocks = worker.pdf_page_blocks(["第一段完整结束。", "第二段独立开始。"], 2)

        self.assertEqual([value["content"] for value in blocks], ["第一段完整结束。", "第二段独立开始。"])
        self.assertTrue(all(value["page"] == 2 for value in blocks))

    def test_keeps_page_marker_title_and_salutation_separate(self) -> None:
        blocks = worker.pdf_page_blocks(
            ["— 1 —", "关于防御第9号超强台风的安全提示", "各位同学："],
            1,
        )

        self.assertEqual(
            [value["content"] for value in blocks],
            ["— 1 —", "关于防御第9号超强台风的安全提示", "各位同学："],
        )


if __name__ == "__main__":
    unittest.main()
