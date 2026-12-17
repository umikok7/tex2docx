-- Trusted service filter. Uploaded projects cannot supply executable filters.
local function xml(s)
  return s:gsub('&', '&amp;'):gsub('<', '&lt;'):gsub('>', '&gt;'):gsub('"', '&quot;')
end

local function style(block, name)
  return pandoc.Div({block}, pandoc.Attr('', {}, {['custom-style'] = name}))
end

local function split_equations(p)
  local out, current = pandoc.List(), pandoc.List()
  local found = false
  local function flush()
    if #current > 0 then out:insert(pandoc.Para(current)); current = pandoc.List() end
  end
  for _, inline in ipairs(p.content) do
    if inline.t == 'Math' and inline.mathtype == 'DisplayMath' then
      found = true; flush()
      out:insert(style(pandoc.Para({inline}), 'Equation'))
    else current:insert(inline) end
  end
  if found then flush(); return out end
end

function Pandoc(doc)
  local chapters = doc.meta['tex2docx-has-chapters'] == true
  local appendix, cover = false, false
  local counters = {0, 0, 0, 0, 0, 0}
  local toc = pandoc.List()
  local blocks = pandoc.List()
  local cover_line = 0
  for _, block in ipairs(doc.blocks) do
    local text = pandoc.utils.stringify(block)
    if text == 'TEX2DOCXAPPENDIXPLACEHOLDER' then
      appendix = true; counters = {0, 0, 0, 0, 0, 0}
    elseif text == 'TEX2DOCXCOVERSTART' then
      cover = true; cover_line = 0
    elseif text == 'TEX2DOCXCOVEREND' then
      cover = false
    elseif text == 'TEX2DOCXBIBLIOGRAPHYPLACEHOLDER' then
      blocks:insert(pandoc.Div({}, pandoc.Attr('refs')))
    elseif block.t == 'Header' then
      local unnumbered = block.classes:includes('unnumbered')
      if not unnumbered then
        local level = block.level
        counters[level] = counters[level] + 1
        for i = level + 1, 6 do counters[i] = 0 end
        local parts = {}
        for i = 1, level do
          parts[i] = i == 1 and appendix and string.char(64 + counters[1]) or tostring(counters[i])
        end
        local number = table.concat(parts, '.')
        local prefix = number .. '　'
        if chapters and level == 1 then prefix = appendix and ('附录 ' .. number .. '　') or ('第 ' .. number .. ' 章　') end
        block.content:insert(1, pandoc.Str(prefix))
        block.classes:insert('unnumbered')
      end
      if block.level <= 2 then toc:insert({id = block.identifier, content = block.content:clone(), level = block.level}) end
      blocks:insert(block)
    elseif cover and (block.t == 'Para' or block.t == 'Plain') then
      cover_line = cover_line + 1
      local name = cover_line == 1 and 'Cover Title' or (cover_line == 2 and 'Cover Subtitle' or 'Cover Info')
      blocks:insert(style(block, name))
    else blocks:insert(block) end
  end
  local result = pandoc.List()
  for _, block in ipairs(blocks) do
    if pandoc.utils.stringify(block) == 'TEX2DOCXTOCPLACEHOLDER' then
      result:insert(style(pandoc.Para({pandoc.Str('目录')}), 'TOC Heading'))
      result:insert(pandoc.RawBlock('openxml', '<w:p><w:r><w:fldChar w:fldCharType="begin" w:dirty="true"/></w:r><w:r><w:instrText xml:space="preserve"> TOC \\o "1-2" \\h \\z \\u </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r></w:p>'))
      for _, heading in ipairs(toc) do
        result:insert(style(pandoc.Para({pandoc.Link(heading.content, '#' .. heading.id)}), heading.level == 1 and 'TOC 1' or 'TOC 2'))
      end
      result:insert(pandoc.RawBlock('openxml', '<w:p><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>'))
    else result:insert(block) end
  end
  doc.blocks = result
  -- Subfigures are presented sequentially to keep captions and images editable.
  doc = doc:walk({Figure = function(fig)
    local index = 0
    for _, child in ipairs(fig.content) do
      if child.t == 'Figure' then
        index = index + 1
        if #child.caption.long > 0 and child.caption.long[1].content then
          child.caption.long[1].content:insert(1, pandoc.Str('(' .. string.char(96 + index) .. ')　'))
        end
      end
    end
    return fig
  end})
  return doc:walk({Para = split_equations})
end
